package main

import (
	"context"
	"encoding/json"
	"sync"
	"testing"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"media-pipeline/model"
)

type fakeAcknowledger struct {
	mu   sync.Mutex
	acks int
	nack []bool
}

func (f *fakeAcknowledger) Ack(uint64, bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.acks++
	return nil
}

func (f *fakeAcknowledger) Nack(_ uint64, _ bool, requeue bool) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.nack = append(f.nack, requeue)
	return nil
}

func (f *fakeAcknowledger) Reject(uint64, bool) error { return nil }

func delivery(t *testing.T, body string, ack amqp.Acknowledger) amqp.Delivery {
	t.Helper()
	return amqp.Delivery{
		Acknowledger: ack,
		DeliveryTag:  1,
		MessageId:    "test-delivery",
		Body:         []byte(body),
	}
}

func TestHandleTaskAcksValidTask(t *testing.T) {
	task := model.New("keynote.mp4", model.Res1080p)
	body, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	ack := &fakeAcknowledger{}
	handleTask(context.Background(), delivery(t, string(body), ack), 1, time.Millisecond)

	if ack.acks != 1 {
		t.Errorf("ACKs = %d, want 1", ack.acks)
	}
	if len(ack.nack) != 0 {
		t.Errorf("NACKs = %v, want none", ack.nack)
	}
}

func TestHandleTaskRejectsInvalidPayloads(t *testing.T) {
	tests := []struct {
		name string
		body string
	}{
		{"malformed json", `{"id": "bad-task-payload", "filename":`},
		{"unsupported resolution", `{"id":"1","filename":"legacy_tape.avi","resolution":"8k"}`},
	}

	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			ack := &fakeAcknowledger{}
			handleTask(context.Background(), delivery(t, tc.body, ack), 1, time.Millisecond)

			if len(ack.nack) != 1 {
				t.Fatalf("NACKs = %v, want exactly one", ack.nack)
			}
			if ack.nack[0] {
				t.Error("NACK requeue = true, want false (message must go to DLX)")
			}
			if ack.acks != 0 {
				t.Errorf("ACKs = %d, want 0", ack.acks)
			}
		})
	}
}

func TestHandleTaskRequeuesOnCancellation(t *testing.T) {
	task := model.New("keynote.mp4", model.Res720p)
	body, err := json.Marshal(task)
	if err != nil {
		t.Fatalf("marshal: %v", err)
	}

	ctx, cancel := context.WithCancel(context.Background())
	cancel()

	ack := &fakeAcknowledger{}
	handleTask(ctx, delivery(t, string(body), ack), 1, time.Second)

	if len(ack.nack) != 1 {
		t.Fatalf("NACKs = %v, want one on shutdown", ack.nack)
	}
	if !ack.nack[0] {
		t.Error("NACK requeue = false, want true (task must not be lost)")
	}
}
