package rabbitmq

import (
	"fmt"

	amqp "github.com/rabbitmq/amqp091-go"
)

const deadLetterExchange = "messages.dlx"

func declareTopology(channel *amqp.Channel, queues []QueueSpec) error {
	for _, exchange := range []string{"messages", deadLetterExchange} {
		if err := channel.ExchangeDeclare(exchange, "direct", true, false, false, false, nil); err != nil {
			return fmt.Errorf("declare exchange %s: %w", exchange, err)
		}
	}
	for _, spec := range queues {
		args := amqp.Table{
			"x-queue-type":           "quorum",
			"x-dead-letter-exchange": deadLetterExchange,
			"x-dead-letter-strategy": "at-least-once",
			"x-overflow":             "reject-publish",
		}
		if _, err := channel.QueueDeclare(spec.Queue, true, false, false, false, args); err != nil {
			return fmt.Errorf("declare queue %s: %w", spec.Queue, err)
		}
		if err := channel.QueueBind(spec.Queue, spec.RoutingKey, "messages", false, nil); err != nil {
			return fmt.Errorf("bind queue %s: %w", spec.Queue, err)
		}
		dlq := spec.Queue + ".dlq"
		if _, err := channel.QueueDeclare(dlq, true, false, false, false, amqp.Table{"x-queue-type": "quorum"}); err != nil {
			return fmt.Errorf("declare dead-letter queue %s: %w", dlq, err)
		}
		if err := channel.QueueBind(dlq, spec.RoutingKey, deadLetterExchange, false, nil); err != nil {
			return fmt.Errorf("bind dead-letter queue %s: %w", dlq, err)
		}
	}
	return nil
}
