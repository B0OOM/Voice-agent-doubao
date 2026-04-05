package model

type ClientConfig struct {
	RoomID         string `json:"roomId"`
	UserID         string `json:"userId"`
	AIUserID       string `json:"aiUserId"`
	SourceLanguage string `json:"sourceLanguage"`
	TargetLanguage string `json:"targetLanguage"`
}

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

type TaskStatus struct {
	TaskID         string `json:"taskId"`
	RoomID         string `json:"roomId"`
	UserID         string `json:"userId"`
	AIUserID       string `json:"aiUserId"`
	SourceLanguage string `json:"sourceLanguage"`
	TargetLanguage string `json:"targetLanguage"`
	Status         string `json:"status"`
}

type ErrorResponse struct {
	Error  string `json:"error"`
	Detail any    `json:"detail,omitempty"`
}
