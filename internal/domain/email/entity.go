package email

type Sender struct {
	ID    string `json:"id"`
	Email string `json:"email"`
	Name  string `json:"name"`
}

type PayloadSender struct {
	Email string `json:"email"`
	Name  string `json:"name"`
}

type Attachment struct {
	Name    string
	Content []byte
}

type PayloadAttachment struct {
	Name          string `json:"name"`
	ContentBase64 string `json:"content_base64"`
}
