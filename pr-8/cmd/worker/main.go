package main

import (
	"context"
	"flag"
	"log"
	"os"
	"os/signal"
	"sync"
	"syscall"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"

	"media-pipeline/broker"
	"media-pipeline/pipeline"
)

const consumerTag = "worker-pool"

func main() {
	url := flag.String("url", envOr("RABBITMQ_URL", "amqp://guest:guest@localhost:5672/"), "RabbitMQ connection URL")
	workers := flag.Int("workers", 3, "number of concurrent worker goroutines")
	prefetch := flag.Int("prefetch", 3, "QoS prefetch count (unacked deliveries per consumer)")
	workTime := flag.Duration("work-time", time.Second, "simulated transcoding duration per task")
	flag.Parse()

	if err := run(*url, *workers, *prefetch, *workTime); err != nil {
		log.Fatalf("[WORKER] %v", err)
	}
}

func run(url string, workers, prefetch int, workTime time.Duration) error {
	if workers < 1 {
		workers = 1
	}
	if prefetch < 1 {
		prefetch = 1
	}

	log.Printf("[WORKER] Connecting to RabbitMQ at %s...", url)
	conn, err := broker.Dial(url, 20, 2*time.Second)
	if err != nil {
		return err
	}
	defer conn.Close()

	ch, err := broker.OpenChannel(conn, prefetch)
	if err != nil {
		return err
	}
	defer ch.Close()
	log.Printf("[WORKER] Successfully connected. Declaring queues and DLX binding...")

	msgs, err := ch.Consume(broker.QueueVideoTasks, consumerTag, false, false, false, false, nil)
	if err != nil {
		return err
	}

	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()

	log.Printf("[WORKER] Starting Worker Pool with %d concurrent goroutines (QoS Prefetch=%d)...", workers, prefetch)

	var wg sync.WaitGroup
	for id := 1; id <= workers; id++ {
		wg.Add(1)
		go func(id int) {
			defer wg.Done()
			for delivery := range msgs {
				handleTask(ctx, delivery, id, workTime)
			}
		}(id)
	}

	<-ctx.Done()
	log.Printf("[WORKER] Shutdown signal received. Draining in-flight tasks, no new deliveries...")

	if err := ch.Cancel(consumerTag, false); err != nil {
		log.Printf("[WORKER] [WARN] Cancel consumer: %v", err)
	}
	wg.Wait()
	log.Printf("[WORKER] All workers stopped. Connection closed.")
	return nil
}

func handleTask(ctx context.Context, d amqp.Delivery, workerID int, workTime time.Duration) {
	task, err := pipeline.Decode(d.Body)
	if err != nil {
		log.Printf("[WORKER-%d] [ERROR] Invalid task (delivery %q): %v -> sending NACK (requeue=false) to DLX",
			workerID, d.MessageId, err)
		if nackErr := d.Nack(false, false); nackErr != nil {
			log.Printf("[WORKER-%d] [ERROR] NACK failed: %v", workerID, nackErr)
		}
		return
	}

	log.Printf("[WORKER-%d] Received task ID=%s Filename=%q Res=%q", workerID, task.ID, task.Filename, task.Resolution)

	if err := pipeline.Process(ctx, workTime); err != nil {
		log.Printf("[WORKER-%d] [WARN] Task ID=%s interrupted: %v -> requeue", workerID, task.ID, err)
		if nackErr := d.Nack(false, true); nackErr != nil {
			log.Printf("[WORKER-%d] [ERROR] NACK failed: %v", workerID, nackErr)
		}
		return
	}

	if err := d.Ack(false); err != nil {
		log.Printf("[WORKER-%d] [ERROR] ACK failed for task ID=%s: %v", workerID, task.ID, err)
		return
	}
	log.Printf("[WORKER-%d] [DONE] Task ID=%s processed successfully -> Sending ACK", workerID, task.ID)
}

func envOr(key, fallback string) string {
	if v := os.Getenv(key); v != "" {
		return v
	}
	return fallback
}
