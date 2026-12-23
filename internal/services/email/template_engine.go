package email

import (
	"bytes"
	"fmt"
	htmltemplate "html/template"
	"strings"
	texttemplate "text/template"

	domainemail "service-sender/internal/domain/email"
)

func renderEmailContent(reqSubject, reqText, reqHTML, templateKey string, templateData map[string]any, appName string) (string, string, string, error) {
	subject := strings.TrimSpace(reqSubject)
	textBody := strings.TrimSpace(reqText)
	htmlBody := strings.TrimSpace(reqHTML)
	key := strings.TrimSpace(templateKey)
	if key == "" {
		if subject == "" {
			return "", "", "", domainemail.ErrSubjectRequired
		}
		if textBody == "" && htmlBody == "" {
			return "", "", "", domainemail.ErrBodyRequired
		}
		return subject, textBody, htmlBody, nil
	}
	tpl, ok := defaultTemplates[key]
	if !ok {
		return "", "", "", domainemail.ErrTemplateNotFound
	}
	data := map[string]any{"AppName": appName, "Subject": subject}
	for name, value := range templateData {
		data[name] = value
	}
	if key == "otp" || key == "password_reset" {
		delete(data, "Subject")
		data["AppName"] = appName
	}
	renderedSubject, err := renderTextTemplate("email_subject", tpl.Subject, data)
	if err != nil {
		return "", "", "", fmt.Errorf("render subject: %w", err)
	}
	renderedText, err := renderTextTemplate("email_text", tpl.Text, data)
	if err != nil {
		return "", "", "", fmt.Errorf("render text: %w", err)
	}
	renderedHTML, err := renderHTMLTemplate("email_html", tpl.HTML, data)
	if err != nil {
		return "", "", "", fmt.Errorf("render html: %w", err)
	}
	if textBody != "" {
		renderedText = textBody
	}
	if htmlBody != "" {
		renderedHTML = htmlBody
	}
	renderedSubject = strings.TrimSpace(renderedSubject)
	renderedText = strings.TrimSpace(renderedText)
	renderedHTML = strings.TrimSpace(renderedHTML)
	if renderedSubject == "" {
		return "", "", "", domainemail.ErrSubjectRequired
	}
	if renderedText == "" && renderedHTML == "" {
		return "", "", "", domainemail.ErrBodyRequired
	}
	return renderedSubject, renderedText, renderedHTML, nil
}

func renderTextTemplate(name, content string, data map[string]any) (string, error) {
	tpl, err := texttemplate.New(name).Parse(content)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}

func renderHTMLTemplate(name, content string, data map[string]any) (string, error) {
	tpl, err := htmltemplate.New(name).Parse(content)
	if err != nil {
		return "", err
	}
	var buf bytes.Buffer
	if err := tpl.Execute(&buf, data); err != nil {
		return "", err
	}
	return buf.String(), nil
}
