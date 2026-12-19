package queue

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

const (
	TaskTypeEvent = "event:v1"
	QueueDefault  = "default"
)

type asynqClient struct {
	c           *asynq.Client
	taskTimeout time.Duration
}

func NewClient(rdb *redis.Client, taskTimeout time.Duration) Queue {
	return &asynqClient{c: asynq.NewClientFromRedisClient(rdb), taskTimeout: taskTimeout}
}

func (q *asynqClient) Enqueue(ctx context.Context, t Task) error {
	// 载荷只能有任务 ID 和群内部ID：任务超时或进程崩溃时 asynq 会连同载荷一起归档并保留 90 天，消息内容只能放在任务暂存里。
	b, err := json.Marshal(t.Payload)
	if err != nil {
		return err
	}
	_, err = q.c.EnqueueContext(ctx, asynq.NewTask(TaskTypeEvent, b),
		asynq.TaskID(t.ID),
		asynq.Queue(QueueDefault),
		asynq.MaxRetry(0),
		asynq.Timeout(q.taskTimeout),
	)
	return err
}

type Options struct {
	Concurrency int
	TaskTimeout time.Duration
	Log         *slog.Logger
}

type asynqServer struct {
	srv *asynq.Server
	log *slog.Logger
}

func NewServer(rdb *redis.Client, o Options) Server {
	log := o.Log
	if log == nil {
		log = slog.Default()
	}
	srv := asynq.NewServerFromRedisClient(rdb, asynq.Config{
		Concurrency: o.Concurrency,
		Queues:      map[string]int{QueueDefault: 1},
		// 必须比任务总超时长：到时间还没结束的任务会被放回队列，之后再执行一次，造成重复执行和重复的执行记录。
		ShutdownTimeout: o.TaskTimeout + 10*time.Second,
		// 不能随进程信号取消，否则一关机正在执行的任务全被记成失败。
		BaseContext: func() context.Context { return context.Background() },
		Logger:      slogAdapter{log},
		LogLevel:    asynq.WarnLevel,
	})
	return &asynqServer{srv: srv, log: log}
}

func (s *asynqServer) Serve(ctx context.Context, h Handler) error {
	mux := asynq.NewServeMux()
	mux.HandleFunc(TaskTypeEvent, func(ctx context.Context, at *asynq.Task) error {
		var p EventPayload
		if err := json.Unmarshal(at.Payload(), &p); err != nil {
			s.log.Warn("queue: bad payload", "type", at.Type(), "err", err)
			return nil
		}
		h(ctx, Task{ID: p.TaskID, Payload: p})
		return nil
	})
	if err := s.srv.Start(mux); err != nil {
		return fmt.Errorf("queue: start: %w", err)
	}
	<-ctx.Done()
	s.srv.Shutdown()
	return nil
}

type slogAdapter struct{ l *slog.Logger }

func (a slogAdapter) Debug(args ...any) {}
func (a slogAdapter) Info(args ...any)  {}
func (a slogAdapter) Warn(args ...any)  { a.l.Warn(fmt.Sprint(args...), "component", "asynq") }
func (a slogAdapter) Error(args ...any) { a.l.Error(fmt.Sprint(args...), "component", "asynq") }
func (a slogAdapter) Fatal(args ...any) { a.l.Error(fmt.Sprint(args...), "component", "asynq") }
