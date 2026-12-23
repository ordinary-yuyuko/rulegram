package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"time"
)

const (
	TaskTypeEvent  = "event:v1"
	TaskTypeDelete = "delete:v1"
)

type Task struct {
	ID      string
	Type    string
	Payload json.RawMessage
	Delay   time.Duration
}

type EventPayload struct {
	TaskID  string `json:"task_id"`
	GroupID int64  `json:"group_id"`
	Trigger string `json:"trigger"`
	BotID   int64  `json:"bot_id"`
	Epoch   int64  `json:"epoch"`
}

type DeletePayload struct {
	GroupID     int64         `json:"group_id"`
	BotID       int64         `json:"bot_id"`
	Epoch       int64         `json:"epoch"`
	MessageID   int           `json:"message_id"`
	Action      string        `json:"action"`
	ServiceKind string        `json:"service_kind,omitempty"`
	Blueprint   *DeleteSource `json:"blueprint,omitempty"`
}

type DeleteSource struct {
	ID       int64  `json:"id"`
	Name     string `json:"name"`
	Version  int    `json:"version"`
	NodeID   string `json:"node_id"`
	NodeName string `json:"node_name"`
	TaskID   string `json:"task_id"`
}

func DeleteTaskID(groupID, botID int64, messageID int) string {
	return fmt.Sprintf("del-%d-%d-%d", groupID, botID, messageID)
}

type Queue interface {
	Enqueue(ctx context.Context, t Task) error
}

type Handler func(ctx context.Context, t Task)

type Server interface {
	Serve(ctx context.Context, handlers map[string]Handler) error
}
