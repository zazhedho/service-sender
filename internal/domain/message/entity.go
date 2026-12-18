package message

import "time"

type Job struct {
	ID                string    `gorm:"type:uuid;primaryKey"`
	Channel           Channel   `gorm:"type:text;not null"`
	Type              string    `gorm:"type:text;not null"`
	SenderID          string    `gorm:"type:text;not null"`
	Recipient         string    `gorm:"type:text;not null"`
	Subject           *string   `gorm:"type:text"`
	TemplateKey       *string   `gorm:"type:text"`
	IdempotencyKey    *string   `gorm:"type:text"`
	RequestHash       []byte    `gorm:"type:bytea;not null"`
	Status            Status    `gorm:"type:text;not null"`
	Attempts          int       `gorm:"not null"`
	ProviderMessageID *string   `gorm:"type:text"`
	LastError         *string   `gorm:"type:text"`
	CreatedAt         time.Time `gorm:"not null"`
	PublishedAt       *time.Time
	ProcessingAt      *time.Time
	SentAt            *time.Time
	FailedAt          *time.Time
	UpdatedAt         time.Time `gorm:"not null"`
}

func (Job) TableName() string { return "messages" }

type OutboxEntry struct {
	JobID      string    `gorm:"type:uuid;primaryKey"`
	RoutingKey string    `gorm:"type:text;not null"`
	Payload    []byte    `gorm:"type:bytea;not null"`
	Attempts   int       `gorm:"not null"`
	NextTryAt  time.Time `gorm:"not null"`
	CreatedAt  time.Time `gorm:"not null"`
}

func (OutboxEntry) TableName() string { return "message_outbox" }

type NewMessage struct {
	Job    Job
	Outbox OutboxEntry
}

type OutboxResult struct {
	JobID     string
	Published bool
	NextTryAt time.Time
}

type ProviderEvent struct {
	Email  string `json:"email"`
	Event  string `json:"event"`
	Date   string `json:"date"`
	Reason string `json:"reason,omitempty"`
}
