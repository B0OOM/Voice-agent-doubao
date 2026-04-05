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

type voiceChatClient interface {
	Start(ctx context.Context, cfg *config.AppConfig, taskID string) ([]byte, error)
	Stop(ctx context.Context, cfg *config.AppConfig, taskID string) ([]byte, error)
}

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

func (s *Server) health(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"status": "ok"})
}

func (s *Server) clientConfig(c *gin.Context) {
	c.JSON(http.StatusOK, s.config.PublicConfig())
}

func (s *Server) startVoiceChat(c *gin.Context) {
	var request model.StartTaskRequest
	if err := bindOptionalJSON(c, &request); err != nil {
		writeError(c, http.StatusBadRequest, "invalid start request", err.Error())
		return
	}

	pair, err := s.config.ResolveTranslationPair(request.SourceLanguage, request.TargetLanguage)
	if err != nil {
		writeError(c, http.StatusBadRequest, "invalid translation language pair", err.Error())
		return
	}

	runtimeConfig := s.config.Clone()
	if err := runtimeConfig.ApplyOverrides("", 0, nil, pair.Source.Code, pair.Target.Code); err != nil {
		writeError(c, http.StatusBadRequest, "invalid translation language pair", err.Error())
		return
	}

	taskID := uuid.NewString()

	if s.nativeRTC != nil {
		if err := s.nativeRTC.Start(runtimeConfig, taskID); err != nil {
			if errors.Is(err, nativertc.ErrSessionBusy) {
				writeError(c, http.StatusConflict, "native rtc session already running", err.Error())
				return
			}
			writeError(c, http.StatusBadGateway, "start native rtc failed", err.Error())
			return
		}
	}

	if _, err := s.voiceChat.Start(c.Request.Context(), runtimeConfig, taskID); err != nil {
		if s.nativeRTC != nil {
			_ = s.nativeRTC.Stop(taskID)
		}
		handleVoiceChatError(c, err)
		return
	}

	status := model.TaskStatus{
		TaskID:         taskID,
		RoomID:         runtimeConfig.RoomID,
		UserID:         runtimeConfig.UserID,
		AIUserID:       runtimeConfig.AIUserID,
		SourceLanguage: pair.Source.Code,
		TargetLanguage: pair.Target.Code,
		Status:         "running",
	}

	s.tasks.Save(status)
	if s.sessions != nil {
		s.sessions.PublishTask("task.started", status)
	}

	c.JSON(http.StatusOK, model.StartTaskResponse{
		TaskID:         status.TaskID,
		RoomID:         status.RoomID,
		UserID:         status.UserID,
		AIUserID:       status.AIUserID,
		SourceLanguage: status.SourceLanguage,
		TargetLanguage: status.TargetLanguage,
		Status:         status.Status,
	})
}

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

	nativeErr := error(nil)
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
	if s.sessions != nil {
		s.sessions.PublishTask("task.stopped", status)
		s.sessions.DeleteTask(request.TaskID)
	}
	s.tasks.Delete(request.TaskID)

	c.JSON(http.StatusOK, gin.H{"taskId": request.TaskID, "status": "stopped"})
}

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
		case <-time.After(20 * time.Second):
			_, _ = c.Writer.Write([]byte(": keep-alive\n\n"))
			flusher.Flush()
		}
	}
}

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

func writeError(c *gin.Context, statusCode int, message string, detail any) {
	c.JSON(statusCode, model.ErrorResponse{
		Error:  message,
		Detail: detail,
	})
}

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
