package broker

import (
	"fmt"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
)

const (
	QueueVideoTasks      = "video_tasks"
	ExchangeDLX          = "tasks_dlx"
	QueueDLQ             = "video_tasks_dlq"
	RoutingKeyDeadLetter = "dead_letter"
)

func Dial(url string, attempts int, delay time.Duration) (*amqp.Connection, error) {
	if attempts < 1 {
		attempts = 1
	}
	var lastErr error
	for i := 1; i <= attempts; i++ {
		conn, err := amqp.Dial(url)
		if err == nil {
			return conn, nil
		}
		lastErr = err
		if i < attempts {
			time.Sleep(delay)
		}
	}
	return nil, fmt.Errorf("cannot connect to %s after %d attempts: %w", url, attempts, lastErr)
}

func OpenChannel(conn *amqp.Connection, prefetch int) (*amqp.Channel, error) {
	ch, err := conn.Channel()
	if err != nil {
		return nil, fmt.Errorf("open channel: %w", err)
	}
	if err := DeclareTopology(ch); err != nil {
		ch.Close()
		return nil, err
	}
	if prefetch > 0 {
		if err := ch.Qos(prefetch, 0, false); err != nil {
			ch.Close()
			return nil, fmt.Errorf("set qos: %w", err)
		}
	}
	return ch, nil
}

func DeclareTopology(ch *amqp.Channel) error {
	if err := ch.ExchangeDeclare(ExchangeDLX, amqp.ExchangeDirect, true, false, false, false, nil); err != nil {
		return fmt.Errorf("declare exchange %s: %w", ExchangeDLX, err)
	}
	dlq, err := ch.QueueDeclare(QueueDLQ, true, false, false, false, nil)
	if err != nil {
		return fmt.Errorf("declare queue %s: %w", QueueDLQ, err)
	}
	if err := ch.QueueBind(dlq.Name, RoutingKeyDeadLetter, ExchangeDLX, false, nil); err != nil {
		return fmt.Errorf("bind %s -> %s: %w", QueueDLQ, ExchangeDLX, err)
	}
	args := amqp.Table{
		"x-dead-letter-exchange":    ExchangeDLX,
		"x-dead-letter-routing-key": RoutingKeyDeadLetter,
	}
	if _, err := ch.QueueDeclare(QueueVideoTasks, true, false, false, false, args); err != nil {
		return fmt.Errorf("declare queue %s: %w", QueueVideoTasks, err)
	}
	return nil
}
