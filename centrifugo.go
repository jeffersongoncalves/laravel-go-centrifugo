// Package centrifugo is a Centrifugo client for Laravel for Go: broadcast events through the
// server HTTP API and sign HS256 connection/subscription JWTs for the browser client.
//
// Laravel for Go's broadcasting config only builds reverb, log and discard connections, so this
// is a standalone service. It also implements broadcast.Connection, for a broadcaster you
// build yourself.
package centrifugo

import (
	"context"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"maps"
	"strings"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/auth"
	"go.laravel.com/broadcast"
	"go.laravel.com/config"
	"go.laravel.com/httpclient"
	"go.laravel.com/routing"
	"go.laravel.com/web"
)

// ErrNoSecret is returned when signing without CENTRIFUGO_TOKEN_HMAC_SECRET.
var ErrNoSecret = errors.New("centrifugo: token secret is not configured (CENTRIFUGO_TOKEN_HMAC_SECRET)")

// APIError is a non-2xx answer or an error in the body.
type APIError struct {
	Status int
	Body   string
}

func (e *APIError) Error() string {
	return fmt.Sprintf("centrifugo: broadcast failed (%d): %s", e.Status, e.Body)
}

// Config holds the package settings.
type Config struct {
	APIURL      string        // CENTRIFUGO_API_URL, default "http://127.0.0.1:8000/api"
	APIKey      string        // CENTRIFUGO_API_KEY, sent as X-API-Key
	TokenSecret string        // CENTRIFUGO_TOKEN_HMAC_SECRET, Centrifugo's token_hmac_secret_key
	TokenTTL    time.Duration // CENTRIFUGO_TOKEN_TTL (seconds), default 3600
	// TokenRoute serves the logged-in user's connection token as {"token": ...};
	// default "broadcasting/centrifugo-token", "" = no route.
	TokenRoute string
}

// DefaultConfig is the config without env vars.
func DefaultConfig() Config {
	return Config{APIURL: "http://127.0.0.1:8000/api", TokenTTL: time.Hour, TokenRoute: "broadcasting/centrifugo-token"}
}

// Client is the Centrifugo client.
type Client struct {
	configure []func(cfg *Config)
	config    Config
}

// New returns the package. configure runs after the env vars.
func New(configure ...func(cfg *Config)) *Client {
	cfg := DefaultConfig()
	for _, c := range configure {
		c(&cfg)
	}
	return &Client{configure: configure, config: cfg}
}

// WithConfig returns a client with cfg as is, for use outside the framework's Register.
func WithConfig(cfg Config) *Client { return &Client{config: cfg} }

// Register reads CENTRIFUGO_* and adds the token route.
func (c *Client) Register(app *laravel.Registrar) error {
	env := app.Env()
	cfg := DefaultConfig()
	cfg.APIURL = env.String("CENTRIFUGO_API_URL", cfg.APIURL)
	cfg.APIKey = env.String("CENTRIFUGO_API_KEY", "")
	cfg.TokenSecret = env.String("CENTRIFUGO_TOKEN_HMAC_SECRET", "")
	cfg.TokenTTL = time.Duration(env.Int("CENTRIFUGO_TOKEN_TTL", 3600)) * time.Second
	for _, f := range c.configure {
		f(&cfg)
	}
	c.config = cfg
	app.Services(c)
	if cfg.TokenRoute != "" {
		app.Web(func(route *routing.Router, _ *config.Config) {
			route.Get("/"+strings.Trim(cfg.TokenRoute, "/"), c.TokenHandler).Name("centrifugo.token")
		})
	}
	return nil
}

// From resolves the registered client.
func From(ctx context.Context) *Client { return laravel.ServicesOf[*Client](ctx) }

// API calls any server API method (publish, presence, history, disconnect...) and returns
// the decoded answer.
func (c *Client) API(ctx context.Context, method string, body any) (map[string]any, error) {
	res, err := httpclient.BaseURL(strings.TrimRight(c.config.APIURL, "/")).
		Header("X-API-Key", c.config.APIKey).AcceptJSON().Timeout(5*time.Second).
		JSON(body).Post(ctx, "/"+method)
	if err != nil {
		return nil, err
	}
	var answer map[string]any
	_ = json.Unmarshal(res.Body, &answer)
	if res.Failed() || answer["error"] != nil {
		return nil, &APIError{Status: res.Status, Body: res.Text()}
	}
	return answer, nil
}

// Broadcast sends {event, data} to channels, like Laravel's broadcaster. A "socket" key in
// data is dropped. No channels = no call.
func (c *Client) Broadcast(ctx context.Context, channels []string, event string, data map[string]any) error {
	if len(channels) == 0 {
		return nil
	}
	if _, ok := data["socket"]; ok {
		data = maps.Clone(data)
		delete(data, "socket")
	}
	if data == nil {
		data = map[string]any{}
	}
	_, err := c.API(ctx, "broadcast", map[string]any{
		"channels": channels,
		"data":     map[string]any{"event": event, "data": data},
	})
	return err
}

// Publish implements broadcast.Connection.
func (c *Client) Publish(ctx context.Context, message broadcast.Message) error {
	channels := make([]string, len(message.Channels))
	for i, ch := range message.Channels {
		channels[i] = ch.String()
	}
	return c.Broadcast(ctx, channels, message.Name, message.Payload())
}

var _ broadcast.Connection = (*Client)(nil)

// ConnectionToken returns the JWT for the client connection (sub = userID).
func (c *Client) ConnectionToken(userID string) (string, error) {
	return c.sign(map[string]any{"sub": userID, "exp": c.expiresAt()})
}

// SubscriptionToken returns the JWT for a private channel subscription.
func (c *Client) SubscriptionToken(userID, channel string) (string, error) {
	return c.sign(map[string]any{"sub": userID, "channel": channel, "exp": c.expiresAt()})
}

func (c *Client) expiresAt() int64 { return time.Now().Add(c.config.TokenTTL).Unix() }

func (c *Client) sign(claims map[string]any) (string, error) {
	if c.config.TokenSecret == "" {
		return "", ErrNoSecret
	}
	return SignHS256(claims, c.config.TokenSecret)
}

// TokenHandler answers the logged-in user's connection token as {"token": ...}, with
// sub = auth.ID. A guest gets what Authenticate gives (login or 401).
func (c *Client) TokenHandler(r *web.Request) *web.Response {
	id := auth.ID(r)
	if id == "" {
		return web.Fail(auth.ErrUnauthenticated)
	}
	token, err := c.ConnectionToken(id)
	if err != nil {
		return web.Fail(err)
	}
	return web.JSON(map[string]string{"token": token})
}

// SignHS256 returns base64url(header).base64url(claims).base64url(hmac_sha256).
func SignHS256(claims any, secret string) (string, error) {
	payload, err := json.Marshal(claims)
	if err != nil {
		return "", err
	}
	enc := base64.RawURLEncoding
	unsigned := enc.EncodeToString([]byte(`{"alg":"HS256","typ":"JWT"}`)) + "." + enc.EncodeToString(payload)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(unsigned))
	return unsigned + "." + enc.EncodeToString(mac.Sum(nil)), nil
}

// UserID is Laravel's user id format: the model class with \ → ., then .id
// (App.Models.User.7).
func UserID(model string, id any) string {
	return strings.ReplaceAll(model, `\`, ".") + "." + fmt.Sprint(id)
}
