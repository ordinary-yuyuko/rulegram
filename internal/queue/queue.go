package queue

import "context"

type Task struct {
	ID      string
	Payload EventPayload
}

type EventPayload struct {
	TaskID  string `json:"task_id"`
	GroupID int64  `json:"group_id"`
	Trigger string `json:"trigger"`
}

type Queue interface {
	Enqueue(ctx context.Context, t Task) error
}

type Handler func(ctx context.Context, t Task)

type Server interface {
	Serve(ctx context.Context, h Handler) error
}
