package inbox

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"net/http/httptest"
	"net/url"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"github.com/stretchr/testify/assert"
	"github.com/stretchr/testify/require"

	"github.com/usememos/memos/store"
	teststore "github.com/usememos/memos/store/test"
)

func newConfirmationStore(t *testing.T) store.TelegramConfirmations {
	t.Helper()
	s := teststore.NewTestingStore(t.Context(), t)
	t.Cleanup(func() { require.NoError(t, s.Close()) })
	return s.GetDriver()
}

func TestTelegramPollUsesConfiguredProxy(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 3*time.Second)
	defer cancel()
	connected := make(chan struct{}, 1)
	proxy := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodConnect, r.Method)
		assert.Equal(t, "api.telegram.org:443", r.Host)
		assert.Equal(t, "Basic Zml4dHVyZTpzZWNyZXQ=", r.Header.Get("Proxy-Authorization"))
		assert.Empty(t, r.URL.Path, "the bot token stays inside the Telegram TLS connection")
		w.WriteHeader(http.StatusBadGateway)
		select {
		case connected <- struct{}{}:
		default:
		}
	}))
	t.Cleanup(proxy.Close)
	proxyURL, err := url.Parse(proxy.URL)
	require.NoError(t, err)
	proxyURL.User = url.UserPassword("fixture", "secret")

	queue := newConfirmationStore(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		RunTelegram(ctx, "123:synthetic", 123, proxyURL.String(), queue, func(context.Context, string, string) error {
			t.Error("no message should be delivered")
			return nil
		})
	}()
	select {
	case <-connected:
		cancel()
	case <-ctx.Done():
		t.Error("Telegram did not connect through the configured proxy")
	}
	<-done
}

func TestTelegramSavesOnlyAuthorizedPrivateTextInOrder(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var polls atomic.Int32
	var replies atomic.Int32
	var completedSaves atomic.Int32
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		assert.Equal(t, http.MethodPost, r.Method)
		assert.Equal(t, "application/json", r.Header.Get("Content-Type"))
		if r.URL.EscapedPath() == "/bot123:synthetic/sendMessage" {
			count := replies.Add(1)
			assert.Equal(t, count, completedSaves.Load(), "confirmation must follow the successful write")
			var reply telegramReplyRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&reply))
			assert.EqualValues(t, 123, reply.ChatID)
			assert.Equal(t, "Yes!", reply.Text)
			switch count {
			case 1:
				assert.Equal(t, &telegramReplyParameters{MessageID: 7, AllowSendingWithoutReply: true}, reply.ReplyParameters)
			case 2:
				assert.Equal(t, &telegramReplyParameters{MessageID: 8, AllowSendingWithoutReply: true}, reply.ReplyParameters)
			case 3:
				assert.Nil(t, reply.ReplyParameters)
			default:
				t.Error("unexpected Telegram confirmation")
			}
			_, _ = io.WriteString(w, `{"ok":true}`)
			return
		}
		assert.Equal(t, "/bot123:synthetic/getUpdates", r.URL.EscapedPath())
		var request telegramPollRequest
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		assert.Equal(t, []string{"message"}, request.AllowedUpdates)
		assert.Positive(t, request.Timeout)
		switch polls.Add(1) {
		case 1:
			assert.Zero(t, request.Offset)
			_, _ = io.WriteString(w, `{"ok":true,"result":[
				{"update_id":40,"message":{"message_id":8,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"second"}},
				{"update_id":32,"message":{"message_id":1,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":" \t"}},
				{"update_id":33,"edited_message":{"message_id":1,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"edit"}},
				{"update_id":34,"message":{"message_id":2,"chat":{"id":123,"type":"private"},"text":"missing sender"}},
				{"update_id":35,"message":{"message_id":3,"from":{"id":123},"chat":{"id":123,"type":"private"},"caption":"caption only"}},
				{"update_id":37,"message":{"message_id":5,"from":{"id":456},"chat":{"id":123,"type":"private"},"text":"another sender"}},
				{"update_id":38,"message":{"message_id":6,"from":{"id":123},"chat":{"id":456,"type":"private"},"text":"another chat"}},
				{"update_id":39,"message":{"message_id":7,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"合成笔记\n- [ ] 测试 #收件箱 "}},
				{"update_id":36,"message":{"message_id":4,"from":{"id":123},"chat":{"id":123,"type":"group"},"text":"group"}}]}`)
		case 2:
			assert.EqualValues(t, 40, request.Offset, "the failed write must still be eligible for delivery")
			_, _ = io.WriteString(w, `{"ok":true,"result":[
				{"update_id":41,"message":{"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"fallback"}},
				{"update_id":39,"message":{"message_id":7,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"stale"}},
				{"update_id":40,"message":{"message_id":8,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"second"}},
				{"update_id":40,"message":{"message_id":8,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"duplicate"}}]}`)
		case 3:
			assert.EqualValues(t, 42, request.Offset)
			cancel()
		default:
			t.Error("unexpected Telegram poll")
			cancel()
		}
	}))
	t.Cleanup(server.Close)

	var attempts []string
	saved := make(map[string]string)
	const secondID = "chat:123:message:8"
	pollTelegram(ctx, server.Client(), server.URL, "123:synthetic", 123, newConfirmationStore(t), func(_ context.Context, id, text string) error {
		attempts = append(attempts, id)
		if previous, exists := saved[id]; exists {
			require.Equal(t, previous, text)
			completedSaves.Add(1)
			return nil
		}
		saved[id] = text
		if id == secondID {
			// Simulate a write that persisted even though its caller saw an error.
			return errors.New("synthetic write failure")
		}
		completedSaves.Add(1)
		return nil
	})
	require.EqualValues(t, 3, polls.Load())
	require.EqualValues(t, 3, replies.Load())
	require.Equal(t, []string{"chat:123:message:7", secondID, secondID, "update:41"}, attempts)
	require.Equal(t, map[string]string{
		"chat:123:message:7": "合成笔记\n- [ ] 测试 #收件箱 ", secondID: "second", "update:41": "fallback",
	}, saved)
}

func TestTelegramFailedConfirmationDoesNotRetryNoteOrBlockLaterMessages(t *testing.T) {
	ctx, cancel := context.WithTimeout(t.Context(), 5*time.Second)
	defer cancel()
	var polls atomic.Int32
	var eventsMu sync.Mutex
	var events []string
	record := func(event string) {
		eventsMu.Lock()
		defer eventsMu.Unlock()
		events = append(events, event)
	}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.EscapedPath() {
		case "/bot123:synthetic/getUpdates":
			var request telegramPollRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			if polls.Add(1) == 1 {
				assert.Zero(t, request.Offset)
				_, _ = io.WriteString(w, `{"ok":true,"result":[
					{"update_id":40,"message":{"message_id":7,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"first"}},
					{"update_id":41,"message":{"message_id":8,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"second"}}]}`)
				return
			}
			assert.EqualValues(t, 42, request.Offset, "confirmation failure must not stop the offset from advancing")
			record("checkpoint")
			cancel()
		case "/bot123:synthetic/sendMessage":
			var request telegramReplyRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
			if request.ReplyParameters != nil && request.ReplyParameters.MessageID == 7 {
				record("first confirmation attempt")
				w.WriteHeader(http.StatusServiceUnavailable)
				_, _ = io.WriteString(w, `{"ok":false,"error_code":503,"description":"synthetic transient error"}`)
				return
			}
			assert.Equal(t, &telegramReplyParameters{MessageID: 8, AllowSendingWithoutReply: true}, request.ReplyParameters)
			record("second confirmation")
			_, _ = io.WriteString(w, `{"ok":true}`)
		default:
			t.Error("unexpected Telegram request")
			cancel()
		}
	}))
	t.Cleanup(server.Close)

	pollTelegram(ctx, server.Client(), server.URL, "123:synthetic", 123, newConfirmationStore(t), func(_ context.Context, _, text string) error {
		record("save " + text)
		return nil
	})
	eventsMu.Lock()
	defer eventsMu.Unlock()
	require.Equal(t, []string{"save first", "first confirmation attempt", "first confirmation attempt", "save second", "second confirmation", "checkpoint"}, events)
}

func TestTelegramConfirmationReturnsPlatformDelay(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
		delay  time.Duration
	}{
		{"short rate limit", 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":1}}`, time.Second},
		{"long rate limit", 429, `{"ok":false,"error_code":429,"parameters":{"retry_after":60}}`, time.Minute},
		{"ambiguous response", 502, "unavailable", 0},
	} {
		t.Run(tc.name, func(t *testing.T) {
			var attempts atomic.Int32
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				attempts.Add(1)
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)
			sent, delay := sendTelegramConfirmation(t.Context(), server.Client(), server.URL, 123, 7)
			require.False(t, sent)
			require.Equal(t, tc.delay, delay)
			require.EqualValues(t, 1, attempts.Load())
		})
	}
}

func TestTelegramRateLimitedReceiptsSurvivePollerRestart(t *testing.T) {
	queue := newConfirmationStore(t)
	var replies []int64
	var polls int
	var cancel context.CancelFunc
	var restarted bool
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.EscapedPath() == "/bot123:synthetic/sendMessage" {
			var reply telegramReplyRequest
			assert.NoError(t, json.NewDecoder(r.Body).Decode(&reply))
			replies = append(replies, reply.ReplyParameters.MessageID)
			if len(replies) == 1 {
				w.WriteHeader(429)
				_, _ = io.WriteString(w, `{"ok":false,"error_code":429,"parameters":{"retry_after":60}}`)
			} else {
				_, _ = io.WriteString(w, `{"ok":true}`)
			}
			return
		}
		var request telegramPollRequest
		assert.NoError(t, json.NewDecoder(r.Body).Decode(&request))
		polls++
		if !restarted && polls == 1 {
			_, _ = io.WriteString(w, `{"ok":true,"result":[{"update_id":40,"message":{"message_id":7,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"first"}},{"update_id":41,"message":{"message_id":8,"from":{"id":123},"chat":{"id":123,"type":"private"},"text":"second"}}]}`)
			return
		}
		if !restarted {
			assert.EqualValues(t, 42, request.Offset)
		}
		cancel()
	}))
	t.Cleanup(server.Close)
	var texts []string
	run := func() {
		var ctx context.Context
		ctx, cancel = context.WithTimeout(t.Context(), 4*time.Second)
		defer cancel()
		pollTelegram(ctx, server.Client(), server.URL, "123:synthetic", 123, queue, func(_ context.Context, _, text string) error {
			texts = append(texts, text)
			return nil
		})
	}
	start := time.Now()
	run()
	require.Equal(t, []string{"first", "second"}, texts)
	require.Equal(t, []int64{7}, replies)
	item, err := queue.NextTelegramConfirmation(t.Context(), "123", 123)
	require.NoError(t, err)
	require.NotNil(t, item)
	require.GreaterOrEqual(t, item.DueMillis, start.Add(time.Minute).UnixMilli())
	restarted = true
	run()
	require.Equal(t, []int64{7}, replies, "the stored cooldown applies after restart")
	require.NoError(t, queue.SetTelegramConfirmationDue(t.Context(), "123", 123, item.UpdateID, 1))
	run()
	require.Equal(t, []int64{7, 7, 8}, replies)
	require.NoError(t, queue.QueueTelegramConfirmation(t.Context(), "123", 123, 40, 7))
	item, err = queue.NextTelegramConfirmation(t.Context(), "123", 123)
	require.NoError(t, err)
	require.Nil(t, item, "already completed receipt must not be sent again")
}

func TestTelegramPollReturnsSafeErrors(t *testing.T) {
	for _, tc := range []struct {
		name   string
		status int
		body   string
	}{
		{name: "API failure body", status: http.StatusUnauthorized, body: `{"ok":false,"description":"synthetic secret"}`},
		{name: "missing result", status: http.StatusOK, body: `{"ok":true}`},
		{name: "negative update ID", status: http.StatusOK, body: `{"ok":true,"result":[{"update_id":-1}]}`},
		{name: "offset overflow", status: http.StatusOK, body: `{"ok":true,"result":[{"update_id":9223372036854775807}]}`},
		{name: "malformed JSON", status: http.StatusOK, body: `{"ok":true,"result":[synthetic secret`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
				w.WriteHeader(tc.status)
				_, _ = io.WriteString(w, tc.body)
			}))
			t.Cleanup(server.Close)
			updates, err := getTelegramUpdates(t.Context(), server.Client(), server.URL+"/synthetic-secret/getUpdates", 0, telegramPollTimeout)
			require.Nil(t, updates)
			require.EqualError(t, err, "telegram polling failed")
		})
	}
}

func TestTelegramCancelsInFlightPoll(t *testing.T) {
	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	started := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(_ http.ResponseWriter, r *http.Request) {
		_, _ = io.Copy(io.Discard, r.Body)
		close(started)
		<-r.Context().Done()
	}))
	t.Cleanup(server.Close)
	queue := newConfirmationStore(t)
	done := make(chan struct{})
	go func() {
		defer close(done)
		pollTelegram(ctx, server.Client(), server.URL, "123:synthetic", 123, queue, func(context.Context, string, string) error {
			return errors.New("no update expected")
		})
	}()
	select {
	case <-started:
		cancel()
	case <-time.After(3 * time.Second):
		t.Fatal("Telegram poll did not start")
	}
	select {
	case <-done:
	case <-time.After(3 * time.Second):
		t.Fatal("Telegram poll continued after cancellation")
	}
}
