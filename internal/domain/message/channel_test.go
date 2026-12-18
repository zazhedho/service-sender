package message_test

import (
	"os"
	"regexp"
	"sort"
	"strings"
	"testing"

	domainmessage "service-sender/internal/domain/message"
	"service-sender/internal/testutil/pgtest"
)

func TestEmailChannelRouting(t *testing.T) {
	if got := domainmessage.ChannelEmail.RoutingKey(); got != "message.email.v1" {
		t.Fatalf("RoutingKey() = %q, want message.email.v1", got)
	}
	if got := domainmessage.ChannelEmail.Queue(); got != "message.email" {
		t.Fatalf("Queue() = %q, want message.email", got)
	}
}

func TestChannelsMatchMigration(t *testing.T) {
	files := pgtest.MigrationFiles(t, ".up.sql")
	if len(files) != 1 {
		t.Fatalf("up migrations = %v, want one migration", files)
	}
	sql, err := os.ReadFile(files[0])
	if err != nil {
		t.Fatal(err)
	}
	for _, check := range []struct {
		name string
		want []string
	}{
		{name: "channel", want: channelValues()},
		{name: "status", want: statusValues()},
	} {
		t.Run(check.name, func(t *testing.T) {
			pattern := regexp.MustCompile(`(?i)` + check.name + ` IN \(([^)]*)\)`)
			match := pattern.FindSubmatch(sql)
			if match == nil {
				t.Fatalf("migration has no %s IN constraint", check.name)
			}
			got := strings.Split(strings.ReplaceAll(string(match[1]), "'", ""), ",")
			for i := range got {
				got[i] = strings.TrimSpace(got[i])
			}
			sort.Strings(got)
			want := append([]string(nil), check.want...)
			sort.Strings(want)
			if strings.Join(got, ",") != strings.Join(want, ",") {
				t.Fatalf("migration %s values = %v, want %v", check.name, got, want)
			}
		})
	}
}

func channelValues() []string {
	values := make([]string, len(domainmessage.Channels))
	for i, channel := range domainmessage.Channels {
		values[i] = string(channel)
	}
	return values
}

func statusValues() []string {
	return []string{string(domainmessage.StatusQueued), string(domainmessage.StatusPublished), string(domainmessage.StatusProcessing), string(domainmessage.StatusRetrying), string(domainmessage.StatusSent), string(domainmessage.StatusFailed)}
}
