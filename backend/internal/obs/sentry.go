package obs

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"net/http"
	"net/url"
	"regexp"

	"github.com/getsentry/sentry-go"
	"github.com/getsentry/sentry-go/attribute"
	sentryhttp "github.com/getsentry/sentry-go/http"
	sentryslog "github.com/getsentry/sentry-go/slog"
)

// SentryServerName replaces the host name on every event, so Sentry never learns the machine's name (OPS-12).
const SentryServerName = "humai"

// quoted matches a quoted string inside an error or log message. Go's %q, JSON syntax errors and browser
// "… is not valid JSON" messages quote the input they choke on, which could be player text, so every quoted string
// is replaced before an event leaves the server.
var quoted = regexp.MustCompile("\"(?:[^\"\\\\]|\\\\.)*\"|'(?:[^'\\\\]|\\\\.)*'|`[^`]*`")

// RedactQuoted replaces every quoted string in s with "[redacted]".
func RedactQuoted(s string) string { return quoted.ReplaceAllString(s, `"`+Redacted+`"`) }

// SentryOptions configures the server's error tracking (OPS-12).
type SentryOptions struct {
	DSN              string // empty: StartSentry returns a disabled Sentry and nothing is sent
	Environment      string
	Release          string
	TracesSampleRate float64
	// Transport replaces the HTTP transport in tests.
	Transport sentry.Transport
}

// Sentry is the server's Sentry client. Its zero value (and a nil *Sentry) is disabled: every method is a no-op.
type Sentry struct{ enabled bool }

// StartSentry initialises the Sentry SDK with the privacy settings of OPS-12: no default PII, no headers, cookies,
// bodies or query strings, a generic server name, and BeforeSend hooks that strip what's left (scrubEvent).
// Call it before NewLogger, so the log handler it returns can find the client.
func StartSentry(opts SentryOptions) (*Sentry, error) {
	if opts.DSN == "" {
		return &Sentry{}, nil
	}
	off := &sentry.KeyValueCollectionBehavior{Mode: sentry.CollectionOff}
	err := sentry.Init(sentry.ClientOptions{
		Dsn:              opts.DSN,
		Environment:      opts.Environment,
		Release:          opts.Release,
		ServerName:       SentryServerName,
		AttachStacktrace: true,
		EnableTracing:    opts.TracesSampleRate > 0,
		TracesSampleRate: opts.TracesSampleRate,
		SendDefaultPII:   false,
		DataCollection: &sentry.DataCollection{
			UserInfo:    sentry.Set(false),
			Cookies:     off,
			HTTPHeaders: &sentry.HeaderCollectionConfig{Request: off, Response: off},
			HTTPBodies:  []sentry.BodyType{},
			QueryParams: off,
		},
		BeforeSend:            func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event { return scrubEvent(e) },
		BeforeSendTransaction: func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event { return scrubEvent(e) },
		BeforeSendLog: func(l *sentry.Log) *sentry.Log {
			l.Body = RedactQuoted(l.Body)
			for k, v := range l.Attributes { // an "err" attribute arrives as its string
				if v.Type() == attribute.STRING {
					l.Attributes[k] = attribute.StringValue(RedactQuoted(v.AsString()))
				}
			}
			return l
		},
		BeforeBreadcrumb: func(b *sentry.Breadcrumb, _ *sentry.BreadcrumbHint) *sentry.Breadcrumb {
			b.Message = RedactQuoted(b.Message)
			b.Data = nil
			return b
		},
		Transport: opts.Transport,
	})
	if err != nil {
		return nil, fmt.Errorf("sentry: %w", err) // sentry's own error, which doesn't echo the DSN
	}
	return &Sentry{enabled: true}, nil
}

// Enabled reports whether events are sent.
func (s *Sentry) Enabled() bool { return s != nil && s.enabled }

// LogHandler returns the handler NewLogger adds beside the JSON output: records at info and above become Sentry
// logs, and records at error and above also become Sentry issues. nil when disabled. NewLogger's guard runs first,
// so attributes named like player text arrive here already redacted.
func (s *Sentry) LogHandler() slog.Handler {
	if !s.Enabled() {
		return nil
	}
	logs := sentryslog.Option{LogLevel: []slog.Level{slog.LevelInfo, slog.LevelWarn, slog.LevelError, sentryslog.LevelFatal}}.
		NewSentryHandler(context.Background())
	return fanout{logs, issueHandler{}}
}

// Middleware traces plain HTTP routes and reports their panics (then re-panics, so net/http behaves as before).
// It returns h unchanged when disabled. Don't wrap /ws: a game socket lives for minutes and carries chat.
func (s *Sentry) Middleware(h http.Handler) http.Handler {
	if !s.Enabled() {
		return h
	}
	return sentryhttp.New(sentryhttp.Options{Repanic: true}).Handle(h)
}

// Flush waits for queued events until ctx ends.
func (s *Sentry) Flush(ctx context.Context) error {
	if !s.Enabled() {
		return nil
	}
	if !sentry.FlushWithContext(ctx) {
		return errors.New("sentry: events still queued at the deadline")
	}
	return nil
}

// scrubEvent keeps an event free of personal data whatever an integration added: no user, no request headers,
// cookies, body, query string or environment, and quoted strings removed from messages.
func scrubEvent(e *sentry.Event) *sentry.Event {
	e.User = sentry.User{}
	e.ServerName = SentryServerName
	if e.Request != nil {
		e.Request = &sentry.Request{Method: e.Request.Method, URL: StripQuery(e.Request.URL)}
	}
	e.Message = RedactQuoted(e.Message)
	for i := range e.Exception {
		e.Exception[i].Value = RedactQuoted(e.Exception[i].Value)
	}
	for _, b := range e.Breadcrumbs {
		b.Message = RedactQuoted(b.Message)
		b.Data = nil
	}
	return e
}

// StripQuery drops the query string and fragment of a URL. Unparseable input becomes "".
func StripQuery(raw string) string {
	u, err := url.Parse(raw)
	if err != nil {
		return ""
	}
	u.RawQuery, u.ForceQuery, u.Fragment, u.RawFragment, u.User = "", false, "", "", nil
	return u.String()
}

// issueHandler turns error-level records into Sentry issues: the record's first error attribute becomes the
// exception (with the logging goroutine's stack), the message names the issue, and the other attributes go into a
// "log" context as strings.
type issueHandler struct {
	attrs  []slog.Attr
	prefix string
}

func (issueHandler) Enabled(_ context.Context, l slog.Level) bool { return l >= slog.LevelError }

func (h issueHandler) Handle(ctx context.Context, r slog.Record) error {
	hub := sentry.GetHubFromContext(ctx)
	if hub == nil {
		hub = sentry.CurrentHub()
	}
	fields := map[string]any{}
	var cause error
	add := func(prefix string, a slog.Attr) {
		v := a.Value.Resolve()
		if err, ok := v.Any().(error); ok && v.Kind() == slog.KindAny && cause == nil {
			cause = err
			return
		}
		fields[prefix+a.Key] = v.String()
	}
	for _, a := range h.attrs {
		add("", a)
	}
	r.Attrs(func(a slog.Attr) bool {
		add(h.prefix, a)
		return true
	})
	local := hub.Clone()
	local.ConfigureScope(func(scope *sentry.Scope) {
		scope.SetLevel(sentry.LevelError)
		scope.SetContext("log", fields)
		scope.AddEventProcessor(func(e *sentry.Event, _ *sentry.EventHint) *sentry.Event {
			if cause != nil {
				e.Message = r.Message
			}
			return e
		})
	})
	if cause != nil {
		local.CaptureException(cause)
	} else {
		local.CaptureMessage(r.Message)
	}
	return nil
}

func (h issueHandler) WithAttrs(attrs []slog.Attr) slog.Handler {
	next := make([]slog.Attr, 0, len(h.attrs)+len(attrs))
	next = append(next, h.attrs...)
	for _, a := range attrs {
		next = append(next, slog.Attr{Key: h.prefix + a.Key, Value: a.Value})
	}
	return issueHandler{attrs: next, prefix: h.prefix}
}

func (h issueHandler) WithGroup(name string) slog.Handler {
	if name == "" {
		return h
	}
	return issueHandler{attrs: h.attrs, prefix: h.prefix + name + "."}
}

// fanout sends each record to every handler that is enabled for its level.
type fanout []slog.Handler

func (f fanout) Enabled(ctx context.Context, l slog.Level) bool {
	for _, h := range f {
		if h.Enabled(ctx, l) {
			return true
		}
	}
	return false
}

func (f fanout) Handle(ctx context.Context, r slog.Record) error {
	var errs []error
	for _, h := range f {
		if h.Enabled(ctx, r.Level) {
			errs = append(errs, h.Handle(ctx, r.Clone()))
		}
	}
	return errors.Join(errs...)
}

func (f fanout) WithAttrs(attrs []slog.Attr) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithAttrs(attrs)
	}
	return out
}

func (f fanout) WithGroup(name string) slog.Handler {
	out := make(fanout, len(f))
	for i, h := range f {
		out[i] = h.WithGroup(name)
	}
	return out
}
