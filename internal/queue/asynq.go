package queue

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"time"

	"github.com/hibiken/asynq"
	"github.com/redis/go-redis/v9"
)

const (
	QueueDefault = "default"
	QueueDelete  = "delete"

	deleteTimeout = 30 * time.Second
)

type asynqClient struct {
	c           *asynq.Client
	taskTimeout time.Duration
}

// 群事件任务在 asynq 里的超时要比任务总超时多出等执行位的时间（任务总超时从拿到执行位时才算），否则任务还在等执行位就被 asynq 记成超时。
func NewClient(rdb *redis.Client, taskTimeout, slotWait time.Duration) Queue {
	return &asynqClient{c: asynq.NewClientFromRedisClient(rdb), taskTimeout: taskTimeout + slotWait}
}

func (q *asynqClient) Enqueue(ctx context.Context, t Task) error {
	// 两种载荷（EventPayload、DeletePayload）都只能有 ID 和来源：任务超时或进程崩溃时 asynq 会连同载荷一起归档并保留 90 天，消息内容只能放在任务暂存里。
	opts := []asynq.Option{asynq.TaskID(t.ID), asynq.MaxRetry(0)}
	switch t.Type {
	case TaskTypeEvent:
		opts = append(opts, asynq.Queue(QueueDefault), asynq.Timeout(q.taskTimeout))
	case TaskTypeDelete:
		opts = append(opts, asynq.Queue(QueueDelete), asynq.Timeout(deleteTimeout))
	default:
		return fmt.Errorf("queue: unknown task type %q", t.Type)
	}
	if t.Delay > 0 {
		opts = append(opts, asynq.ProcessIn(t.Delay))
	}
	_, err := q.c.EnqueueContext(ctx, asynq.NewTask(t.Type, t.Payload), opts...)
	if errors.Is(err, asynq.ErrTaskIDConflict) {
		return nil
	}
	return err
}

type Options struct {
	Concurrency int
	TaskTimeout time.Duration
	SlotWait    time.Duration
	// TaskCheckInterval is how long an idle worker waits before polling again; zero keeps asynq's
	// 1s. Shutdown cannot cut that wait short, so tests that stop the app often set it low.
	TaskCheckInterval time.Duration
	Log               *slog.Logger
}

// 必须比 asynq 里群事件任务的超时（任务总超时 + 等执行位，见 NewClient）长：到时间还没结束的任务会被放回队列，之后再执行一次，造成重复执行和重复的执行记录。
func (o Options) ShutdownTimeout() time.Duration {
	return o.TaskTimeout + o.SlotWait + 10*time.Second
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
		// delete:v1 单独一条队列：和蓝图任务同一条时，一次进来上百人会先排进上百个删除任务，蓝图任务要排在它们后面。
		Queues: map[string]int{QueueDefault: 3, QueueDelete: 1},
		// asynq 默认每 5 秒才把到点的延时任务转成待处理，照默认值「N 秒后删除」会晚 5 秒以上。
		DelayedTaskCheckInterval: time.Second,
		TaskCheckInterval:        o.TaskCheckInterval,
		ShutdownTimeout:          o.ShutdownTimeout(),
		// 不能随进程信号取消，否则一关机正在执行的任务全被记成失败。
		BaseContext: func() context.Context { return context.Background() },
		Logger:      slogAdapter{log},
		LogLevel:    asynq.WarnLevel,
	})
	return &asynqServer{srv: srv, log: log}
}

func (s *asynqServer) Serve(ctx context.Context, handlers map[string]Handler) error {
	mux := asynq.NewServeMux()
	for typ, h := range handlers {
		mux.HandleFunc(typ, func(ctx context.Context, at *asynq.Task) error {
			id, _ := asynq.GetTaskID(ctx)
			h(ctx, Task{ID: id, Type: at.Type(), Payload: json.RawMessage(at.Payload())})
			return nil
		})
	}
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
