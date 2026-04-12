package httpapi

import (
	"context"
	"errors"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/google/uuid"

	"voice-agent-backend/internal/config"
	"voice-agent-backend/internal/model"
	"voice-agent-backend/internal/nativertc"
	"voice-agent-backend/internal/session"
	"voice-agent-backend/internal/task"
	"voice-agent-backend/internal/voicechat"
)

type Server struct {
	config    *config.AppConfig
	tasks     *task.Manager
	sessions  *session.Manager
	voiceChat voiceChatClient
	nativeRTC *nativertc.Manager
}

type startTaskPlan struct {
	runtimeConfig *config.AppConfig
	status        model.TaskStatus
}

type voiceChatClient interface {
	Start(ctx context.Context, cfg *config.AppConfig, taskID string) ([]byte, error)
	Stop(ctx context.Context, cfg *config.AppConfig, taskID string) ([]byte, error)
}

// NewRouter 组装后端 HTTP 路由，并把运行时依赖注入到 handler 中。
func NewRouter(cfg *config.AppConfig, tasks *task.Manager, sessions *session.Manager, client voiceChatClient, nativeRTC *nativertc.Manager) *gin.Engine {
	server := &Server{
		config:    cfg,
		tasks:     tasks,
		sessions:  sessions,
		voiceChat: client,
		nativeRTC: nativeRTC,
	}

	router := gin.New()
	router.Use(gin.Logger())
	router.Use(gin.Recovery())
	router.Use(corsMiddleware())

	api := router.Group("/api")
	api.GET("/health", server.health)
	api.GET("/config", server.clientConfig)
	api.POST("/voice-chat/start", server.startVoiceChat)
	api.POST("/voice-chat/stop", server.stopVoiceChat)
	api.GET("/voice-chat/stream", server.streamVoiceChat)

	serveFrontend(router)

	return router
}

// corsMiddleware 为开发环境补上最基本的跨域响应头。
func corsMiddleware() gin.HandlerFunc {
	return func(c *gin.Context) {
		c.Writer.Header().Set("Access-Control-Allow-Origin", "*")
		c.Writer.Header().Set("Access-Control-Allow-Headers", "Content-Type")
		c.Writer.Header().Set("Access-Control-Allow-Methods", "GET,POST,OPTIONS")

		if c.Request.Method == http.MethodOptions {
			c.AbortWithStatus(http.StatusNoContent)
			return
		}

		c.Next()
	}
}

// health 返回最小健康检查结果。
func (s *Server) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

// clientConfig 返回前端可见的公开配置。
func (s *Server) clientConfig(c *gin.Context) {
	c.JSON(http.StatusOK, s.config.PublicConfig())
}

// startVoiceChat 负责一次完整的启动流程：校验参数、准备配置、启动 RTC、调用 OpenAPI、广播任务状态。
func (s *Server) startVoiceChat(c *gin.Context) {
	var request model.StartTaskRequest
	if err := bindOptionalJSON(c, &request); err != nil {
		writeError(c, http.StatusBadRequest, "invalid start request", err.Error())
		return
	}

	plan, err := s.prepareStartTask(request)
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid translation language pair", err.Error())
		return
	}

	if s.nativeRTC != nil {
		if err := s.nativeRTC.Start(plan.runtimeConfig, plan.status.TaskID); err != nil {
			handleNativeRTCStartError(c, err)
			return
		}
	}

	if _, err := s.voiceChat.Start(c.Request.Context(), plan.runtimeConfig, plan.status.TaskID); err != nil {
		if s.nativeRTC != nil {
			_ = s.nativeRTC.Stop(plan.status.TaskID)
		}
		handleVoiceChatError(c, err)
		return
	}

	s.tasks.Save(plan.status)
	s.publishTaskStarted(plan.status)

	c.JSON(http.StatusOK, startTaskResponse(plan.status))
}

// stopVoiceChat 负责一次完整的停止流程：停止 RTC、停止 OpenAPI 任务、广播最终状态并清理内存任务。
func (s *Server) stopVoiceChat(c *gin.Context) {
	var request model.StopTaskRequest
	if err := c.ShouldBindJSON(&request); err != nil {
		writeError(c, http.StatusBadRequest, "invalid stop request", err.Error())
		return
	}

	status, ok := s.tasks.Get(request.TaskID)
	if !ok {
		writeError(c, http.StatusNotFound, "task not found", request.TaskID)
		return
	}

	var nativeErr error
	if s.nativeRTC != nil {
		nativeErr = s.nativeRTC.Stop(request.TaskID)
	}

	if _, err := s.voiceChat.Stop(c.Request.Context(), s.config, request.TaskID); err != nil {
		handleVoiceChatError(c, err)
		return
	}
	if nativeErr != nil {
		writeError(c, http.StatusBadGateway, "stop native rtc failed", nativeErr.Error())
		return
	}

	status.Status = "stopped"
	s.publishTaskStopped(status)
	s.tasks.Delete(request.TaskID)

	c.JSON(http.StatusOK, gin.H{"taskId": request.TaskID, "status": "stopped"})
}

// streamVoiceChat 建立 SSE 长连接，把会话状态持续推送给页面或终端。
func (s *Server) streamVoiceChat(c *gin.Context) {
	if s.sessions == nil {
		writeError(c, http.StatusServiceUnavailable, "session streaming unavailable", nil)
		return
	}

	taskID := strings.TrimSpace(c.Query("taskId"))
	_, events, cancel := s.sessions.Subscribe()
	defer cancel()

	c.Writer.Header().Set("Content-Type", "text/event-stream")
	c.Writer.Header().Set("Cache-Control", "no-cache")
	c.Writer.Header().Set("Connection", "keep-alive")
	flusher, ok := c.Writer.(http.Flusher)
	if !ok {
		writeError(c, http.StatusInternalServerError, "streaming unsupported", nil)
		return
	}
	keepAlive := time.NewTicker(20 * time.Second)
	defer keepAlive.Stop()

	for {
		select {
		case <-c.Request.Context().Done():
			return
		case envelope, ok := <-events:
			if !ok {
				return
			}
			if taskID != "" && !matchesTask(envelope, taskID) {
				continue
			}
			c.SSEvent("session", envelope)
			flusher.Flush()
		case <-keepAlive.C:
			_, _ = c.Writer.Write([]byte(": keep-alive\n\n"))
			flusher.Flush()
		}
	}
}

// prepareStartTask 基于基础配置和本次语言覆盖，生成运行时配置与任务状态。
func (s *Server) prepareStartTask(request model.StartTaskRequest) (startTaskPlan, error) {
	runtimeConfig := s.config.Clone()
	if err := runtimeConfig.ApplyOverrides("", 0, nil, request.SourceLanguage, request.TargetLanguage); err != nil {
		return startTaskPlan{}, err
	}

	taskID := uuid.NewString()
	return startTaskPlan{
		runtimeConfig: runtimeConfig,
		status:        newRunningTaskStatus(taskID, runtimeConfig),
	}, nil
}

// publishTaskStarted 把任务启动事件写入会话层，供 SSE 订阅者消费。
func (s *Server) publishTaskStarted(status model.TaskStatus) {
	if s.sessions == nil {
		return
	}
	s.sessions.PublishTask("task.started", status)
}

// publishTaskStopped 把任务停止事件写入会话层，并清理对应的聚合状态。
func (s *Server) publishTaskStopped(status model.TaskStatus) {
	if s.sessions == nil {
		return
	}
	s.sessions.PublishTask("task.stopped", status)
	s.sessions.DeleteTask(status.TaskID)
}

// bindOptionalJSON 支持“请求体可以为空”的 JSON 绑定。
func bindOptionalJSON(c *gin.Context, target any) error {
	if c.Request.Body == nil {
		return nil
	}

	body, err := io.ReadAll(c.Request.Body)
	if err != nil {
		return err
	}
	if len(strings.TrimSpace(string(body))) == 0 {
		return nil
	}

	c.Request.Body = io.NopCloser(strings.NewReader(string(body)))
	return c.ShouldBindJSON(target)
}

// handleNativeRTCStartError 统一处理 helper 启动失败时的 HTTP 响应。
func handleNativeRTCStartError(c *gin.Context, err error) {
	if errors.Is(err, nativertc.ErrSessionBusy) {
		writeError(c, http.StatusConflict, "native rtc session already running", err.Error())
		return
	}
	writeError(c, http.StatusBadGateway, "start native rtc failed", err.Error())
}

// handleVoiceChatError 把 OpenAPI 错误转换成调用方更容易理解的响应体。
func handleVoiceChatError(c *gin.Context, err error) {
	var apiErr *voicechat.APIError
	if errors.As(err, &apiErr) {
		writeError(c, apiErr.StatusCode, apiErr.Message, gin.H{
			"action": apiErr.Action,
			"body":   apiErr.Body,
		})
		return
	}

	writeError(c, http.StatusBadGateway, "voice chat request failed", err.Error())
}

// newRunningTaskStatus 用运行时配置创建一个处于 running 状态的任务对象。
func newRunningTaskStatus(taskID string, cfg *config.AppConfig) model.TaskStatus {
	return model.TaskStatus{
		TaskID:         taskID,
		RoomID:         cfg.RoomID,
		UserID:         cfg.UserID,
		AIUserID:       cfg.AIUserID,
		SourceLanguage: cfg.SourceLanguage,
		TargetLanguage: cfg.TargetLanguage,
		Status:         "running",
	}
}

// startTaskResponse 把内部任务状态转换成启动接口响应。
func startTaskResponse(status model.TaskStatus) model.StartTaskResponse {
	return model.StartTaskResponse{
		TaskID:         status.TaskID,
		RoomID:         status.RoomID,
		UserID:         status.UserID,
		AIUserID:       status.AIUserID,
		SourceLanguage: status.SourceLanguage,
		TargetLanguage: status.TargetLanguage,
		Status:         status.Status,
	}
}

// writeError 保持错误响应格式一致。
func writeError(c *gin.Context, statusCode int, message string, detail any) {
	c.JSON(statusCode, model.ErrorResponse{
		Error:  message,
		Detail: detail,
	})
}

// matchesTask 判断某条 SSE 消息是否属于指定任务。
func matchesTask(envelope model.SessionEnvelope, taskID string) bool {
	if envelope.Task != nil && envelope.Task.TaskID == taskID {
		return true
	}
	if envelope.Event != nil && envelope.Event.TaskID == taskID {
		return true
	}
	if envelope.State != nil && envelope.State.Task != nil && envelope.State.Task.TaskID == taskID {
		return true
	}
	return false
}

// serveFrontend 在存在前端构建产物时顺手托管静态页面。
func serveFrontend(router *gin.Engine) {
	distDir, ok := resolveFrontendDist()
	if !ok {
		return
	}

	assetsDir := filepath.Join(distDir, "assets")
	if _, err := os.Stat(assetsDir); err == nil {
		router.Static("/assets", assetsDir)
	}

	indexPath := filepath.Join(distDir, "index.html")
	router.GET("/", func(c *gin.Context) {
		c.File(indexPath)
	})

	router.NoRoute(func(c *gin.Context) {
		if strings.HasPrefix(c.Request.URL.Path, "/api/") {
			c.JSON(http.StatusNotFound, model.ErrorResponse{Error: "not found"})
			return
		}
		if c.Request.Method != http.MethodGet {
			c.JSON(http.StatusNotFound, model.ErrorResponse{Error: "not found"})
			return
		}
		c.File(indexPath)
	})
}

// resolveFrontendDist 在几个常见位置里查找前端 dist 目录。
func resolveFrontendDist() (string, bool) {
	candidates := []string{
		filepath.Join("..", "frontend", "dist"),
		filepath.Join("frontend", "dist"),
	}

	for _, candidate := range candidates {
		indexPath := filepath.Join(candidate, "index.html")
		if _, err := os.Stat(indexPath); err == nil {
			return candidate, true
		}
	}

	return "", false
}
