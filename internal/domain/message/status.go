package message

type Status string

const (
	StatusQueued     Status = "queued"
	StatusPublished  Status = "published"
	StatusProcessing Status = "processing"
	StatusRetrying   Status = "retrying"
	StatusSent       Status = "sent"
	StatusFailed     Status = "failed"
)

func CanTransition(from, to Status) bool {
	switch from {
	case StatusQueued:
		return to == StatusPublished || to == StatusProcessing
	case StatusPublished:
		return to == StatusProcessing
	case StatusProcessing:
		return to == StatusRetrying || to == StatusSent || to == StatusFailed
	case StatusRetrying:
		return to == StatusProcessing || to == StatusFailed
	default:
		return false
	}
}

func (s Status) Terminal() bool { return s == StatusSent || s == StatusFailed }
