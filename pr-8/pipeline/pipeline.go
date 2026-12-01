package pipeline

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"media-pipeline/model"
)

func Decode(body []byte) (model.VideoTask, error) {
	var task model.VideoTask
	if err := json.Unmarshal(body, &task); err != nil {
		return model.VideoTask{}, fmt.Errorf("unmarshaling failed: %w", err)
	}
	if err := task.Validate(); err != nil {
		return model.VideoTask{}, fmt.Errorf("validation failed: %w", err)
	}
	return task, nil
}

func Process(ctx context.Context, work time.Duration) error {
	timer := time.NewTimer(work)
	defer timer.Stop()

	select {
	case <-ctx.Done():
		return ctx.Err()
	case <-timer.C:
		return nil
	}
}
