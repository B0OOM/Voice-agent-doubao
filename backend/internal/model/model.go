package model

type StartTaskRequest struct {
	SourceLanguage string `json:"sourceLang"`
	TargetLanguage string `json:"targetLang"`
}

type StartTaskResponse struct {
	TaskID         string `json:"taskId"`
	RoomID         string `json:"roomId"`
	UserID         string `json:"userId"`
	AIUserID       string `json:"aiUserId"`
	SourceLanguage string `json:"sourceLanguage"`
	TargetLanguage string `json:"targetLanguage"`
	Status         string `json:"status"`
}

type StopTaskRequest struct {
	TaskID string `json:"taskId" binding:"required"`
}

// 任务状态数据模型
type TaskStatus struct {
	TaskID         string `json:"taskId"`   //任务唯一标识
	RoomID         string `json:"roomId"`   //RTC房间ID
	UserID         string `json:"userId"`   //用户ID
	AIUserID       string `json:"aiUserId"` //AI助手ID
	SourceLanguage string `json:"sourceLanguage"`
	TargetLanguage string `json:"targetLanguage"`
	Status         string `json:"status"` //当前状态
}

type ErrorResponse struct {
	Error  string `json:"error"`
	Detail any    `json:"detail,omitempty"`
}
