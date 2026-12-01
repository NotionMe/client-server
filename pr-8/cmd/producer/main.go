package main

import (
	"context"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"media-pipeline/broker"
	"media-pipeline/model"
)

func main() {
	url := flag.String("url", envOr("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/"), "RabbitMQ connection URL")
	count := flag.Int("count", 3, "number of valid tasks to publish")
	resolution := flag.String("resolution", string(model.Res1080p), "target resolution for generated tasks")
	broken := flag.Bool("broken", false, "also publish malformed and unsupported tasks (DLQ demo)")
	interval := flag.Duration("interval", 200*time.Millisecond, "delay between publishes")
	flag.Parse()

	if err := run(*url, *count, model.Resolution(*resolution), *broken, *interval); err != nil {
		log.Fatalf("[PRODUCER] %v", err)
	}
}

func run(url string, count int, resolution model.Resolution, broken bool, interval time.Duration) error {
	log.Printf("[PRODUCER] Connecting to RabbitMQ at %s...", url)
	conn, err := broker.Dial(url, 15, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()

	ch, err := broker.OpenChannel(conn, 0)
	if err != nil {
		return err
	}
	defer ch.Close()

	if err := ch.Confirm(false); err != nil {
		return fmt.Errorf("enable publisher confirms: %w", err)
	}
	confirms := ch.NotifyPublish(make(chan amqp.Confirmation, count+1))

	log.Printf("[PRODUCER] Declared queue %q with DLX %q -> %q", broker.QueueVideoTasks, broker.ExchangeDLX, broker.QueueDLQ)

	files := []string{"keynote.mp4", "intro.mov", "demo_reel.mkv", "interview.mp4", "tutorial.webm"}
	published := 0

	for i := 0; i < count; i++ {
		task := model.New(files[i%len(files)], resolution)
		body, err := json.Marshal(task)
		if err != nil {
			return fmt.Errorf("marshal task: %w", err)
		}
		if err := publish(ch, confirms, body, task.ID); err != nil {
			return err
		}
		log.Printf("[PRODUCER] Published task ID=%s Filename=%q Res=%q -> queue %s",
			task.ID, task.Filename, task.Resolution, broker.QueueVideoTasks)
		published++
		time.Sleep(interval)
	}

	if broken {
		if err := publish(ch, confirms, []byte(`{"id": "bad-task-payload", "filename":`), "bad-task-payload"); err != nil {
			return err
		}
		log.Printf("[PRODUCER] Published MALFORMED payload (invalid JSON) -> %s", broker.QueueVideoTasks)

		unsupported := model.New("legacy_tape.avi", model.Resolution("8k"))
		body, err := json.Marshal(unsupported)
		if err != nil {
			return err
		}
		if err := publish(ch, confirms, body, unsupported.ID); err != nil {
			return err
		}
		log.Printf("[PRODUCER] Published UNSUPPORTED task ID=%s Res=%q -> %s",
			unsupported.ID, unsupported.Resolution, broker.QueueVideoTasks)
	}

	log.Printf("[PRODUCER] Done: %d valid task(s) published, broken demo=%t", published, broken)
	return nil
}

func publish(ch *amqp.Channel, confirms <-chan amqp.Confirmation, body []byte, id string) error {
	ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
	defer cancel()

	err := ch.PublishWithContext(ctx, "", broker.QueueVideoTasks, false, false, amqp.Publishing{
		ContentType:  "application/json",
		DeliveryMode: amqp.Persistent,
		MessageId:    id,
		Timestamp:    time.Now().UTC(),
		Body:         body,
	})
	if err != nil {
		return fmt.Errorf("publish %s: %w", id, err)
	}

	select {
	case c, ok := <-confirms:
		if !ok {
			return fmt.Errorf("confirmation channel closed for %s", id)
		}
		if !c.Ack {
			return fmt.Errorf("broker rejected message %s", id)
		}
		return nil
	case <-ctx.Done():
		return fmt.Errorf("no publisher confirmation for %s: %w", id, ctx.Err())
	}
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
