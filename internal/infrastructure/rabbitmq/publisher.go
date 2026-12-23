package rabbitmq

import (
	"context"
	"errors"
	"fmt"
	"net"
	"sync"
	"time"

	amqp "github.com/rabbitmq/amqp091-go"
	"github.com/zazhedho/logus"
)

var (
	ErrUnavailable = errors.New("RabbitMQ publisher unavailable")
	ErrNack        = errors.New("RabbitMQ rejected the message")
	ErrUnroutable  = errors.New("RabbitMQ returned an unroutable message")
)

type QueueSpec struct {
	Queue      string
	RoutingKey string
}

type Publisher struct {
	url    string
	queues []QueueSpec
	stop   chan struct{}
	done   chan struct{}
	close  sync.Once

	publishMu   sync.Mutex
	stateMu     sync.RWMutex
	conn        *amqp.Connection
	channel     *amqp.Channel
	returns     chan amqp.Return
	networkConn net.Conn
}

func New(url string, queues []QueueSpec) *Publisher {
	p := &Publisher{url: url, queues: append([]QueueSpec(nil), queues...), stop: make(chan struct{}), done: make(chan struct{})}
	go p.run()
	return p
}

func (p *Publisher) Publish(ctx context.Context, routingKey, messageID string, body []byte) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	p.publishMu.Lock()
	defer p.publishMu.Unlock()
	if err := ctx.Err(); err != nil {
		return err
	}
	p.stateMu.RLock()
	conn, channel, returns, networkConn := p.conn, p.channel, p.returns, p.networkConn
	p.stateMu.RUnlock()
	if conn == nil || channel == nil || networkConn == nil || conn.IsClosed() || channel.IsClosed() {
		return ErrUnavailable
	}
	drainReturns(returns)
	// Context cancellation alone does not interrupt a blocked AMQP socket write.
	interrupt := make(chan struct{})
	interruptDone := make(chan struct{})
	go func() {
		defer close(interruptDone)
		select {
		case <-ctx.Done():
			_ = networkConn.SetDeadline(time.Now())
		case <-interrupt:
		}
	}()
	defer func() {
		close(interrupt)
		<-interruptDone
	}()
	confirmation, err := channel.PublishWithDeferredConfirmWithContext(ctx, "messages", routingKey, true, false, amqp.Publishing{
		DeliveryMode: amqp.Persistent,
		ContentType:  "application/json",
		MessageId:    messageID,
		Type:         routingKey,
		Timestamp:    time.Now().UTC(),
		Body:         body,
	})
	if err != nil {
		if channel.IsClosed() || conn.IsClosed() || errors.Is(err, amqp.ErrClosed) {
			return fmt.Errorf("%w: %w", ErrUnavailable, err)
		}
		return err
	}
	if confirmation == nil {
		return errors.New("RabbitMQ publisher confirms are disabled")
	}
	acked, err := confirmation.WaitContext(ctx)
	if err != nil {
		return err
	}
	if !acked {
		return ErrNack
	}
	for {
		select {
		case returned, ok := <-returns:
			if !ok {
				return ErrUnavailable
			}
			if returned.MessageId == messageID {
				return fmt.Errorf("%w: %s", ErrUnroutable, returned.ReplyText)
			}
		default:
			return nil
		}
	}
}

func drainReturns(returns <-chan amqp.Return) {
	for {
		select {
		case _, ok := <-returns:
			if !ok {
				return
			}
		default:
			return
		}
	}
}

func (p *Publisher) Close(ctx context.Context) error {
	p.close.Do(func() { close(p.stop) })
	select {
	case <-p.done:
		return nil
	case <-ctx.Done():
		return ctx.Err()
	}
}

func (p *Publisher) run() {
	defer close(p.done)
	backoff := time.Second
	for {
		conn, channel, returns, networkConn, connectionClosed, channelClosed, err := p.connect()
		if err == nil {
			p.setConnection(conn, channel, returns, networkConn)
			backoff = time.Second
			var closeErr *amqp.Error
			select {
			case <-p.stop:
			case closeErr = <-connectionClosed:
			case closeErr = <-channelClosed:
			}
			if closeErr != nil {
				logus.Logf(logus.LevelWarn, "RabbitMQ connection or channel closed: %v", closeErr)
			}
			p.clearConnection(conn)
			_ = channel.Close()
			_ = conn.Close()
			if stopped(p.stop) {
				return
			}
		}
		if !p.wait(backoff) {
			return
		}
		if backoff < 30*time.Second {
			backoff *= 2
			if backoff > 30*time.Second {
				backoff = 30 * time.Second
			}
		}
	}
}

func (p *Publisher) connect() (*amqp.Connection, *amqp.Channel, chan amqp.Return, net.Conn, chan *amqp.Error, chan *amqp.Error, error) {
	dial := amqp.DefaultDial(5 * time.Second)
	var networkConn net.Conn
	conn, err := amqp.DialConfig(p.url, amqp.Config{Dial: func(network, address string) (net.Conn, error) {
		connected, err := dial(network, address)
		if err == nil {
			networkConn = connected
		}
		return connected, err
	}})
	if err != nil {
		return nil, nil, nil, nil, nil, nil, err
	}
	connectionClosed := conn.NotifyClose(make(chan *amqp.Error, 1))
	channel, err := conn.Channel()
	if err != nil {
		_ = conn.Close()
		return nil, nil, nil, nil, nil, nil, err
	}
	channelClosed := channel.NotifyClose(make(chan *amqp.Error, 1))
	if err := declareTopology(channel, p.queues); err != nil {
		_ = channel.Close()
		_ = conn.Close()
		return nil, nil, nil, nil, nil, nil, err
	}
	if err := channel.Confirm(false); err != nil {
		_ = channel.Close()
		_ = conn.Close()
		return nil, nil, nil, nil, nil, nil, err
	}
	returns := channel.NotifyReturn(make(chan amqp.Return, 1))
	return conn, channel, returns, networkConn, connectionClosed, channelClosed, nil
}

func (p *Publisher) setConnection(conn *amqp.Connection, channel *amqp.Channel, returns chan amqp.Return, networkConn net.Conn) {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	p.conn, p.channel, p.returns, p.networkConn = conn, channel, returns, networkConn
}

func (p *Publisher) clearConnection(conn *amqp.Connection) {
	p.stateMu.Lock()
	defer p.stateMu.Unlock()
	if p.conn == conn {
		p.conn, p.channel, p.returns, p.networkConn = nil, nil, nil, nil
	}
}

func (p *Publisher) wait(delay time.Duration) bool {
	timer := time.NewTimer(delay)
	defer timer.Stop()
	select {
	case <-p.stop:
		return false
	case <-timer.C:
		return true
	}
}

func stopped(stop <-chan struct{}) bool {
	select {
	case <-stop:
		return true
	default:
		return false
	}
}
