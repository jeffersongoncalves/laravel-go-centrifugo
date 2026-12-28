package centrifugo_test

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"reflect"
	"strconv"
	"strings"
	"testing"
	"time"

	laravel "go.laravel.com"
	"go.laravel.com/httpclienttest"
	"go.laravel.com/laraveltest"

	cf "github.com/jeffersongoncalves/laravel-go-centrifugo"
)

func configured(cfg *cf.Config) { cfg.APIKey, cfg.TokenSecret = "key", "secret" }

func TestSignsKnownJWT(t *testing.T) {
	// {"sub":"1"} signed with "secret" (cross-checked with Python's hmac/hashlib).
	token, err := cf.SignHS256(map[string]string{"sub": "1"}, "secret")
	if err != nil || token != "eyJhbGciOiJIUzI1NiIsInR5cCI6IkpXVCJ9.eyJzdWIiOiIxIn0.8qZF8vbN3UpcanXFc-mPXJkOPN01-bRch8XX3rToP1U" {
		t.Errorf("SignHS256 = %s, %v", token, err)
	}
	if got := cf.UserID(`App\Models\User`, 7); got != "App.Models.User.7" {
		t.Errorf("UserID = %s", got)
	}
}

func claims(t *testing.T, token string) map[string]any {
	t.Helper()
	data, err := base64.RawURLEncoding.DecodeString(strings.Split(token, ".")[1])
	if err != nil {
		t.Fatal(err)
	}
	var out map[string]any
	if err := json.Unmarshal(data, &out); err != nil {
		t.Fatal(err)
	}
	return out
}

func TestTokensCarryClaims(t *testing.T) {
	token, err := cf.New(configured).SubscriptionToken("u1", "private-orders")
	if err != nil {
		t.Fatal(err)
	}
	c := claims(t, token)
	if c["sub"] != "u1" || c["channel"] != "private-orders" || c["exp"].(float64) < float64(time.Now().Unix()) {
		t.Errorf("claims = %v", c)
	}
	if _, err := cf.New().ConnectionToken("u1"); !errors.Is(err, cf.ErrNoSecret) {
		t.Errorf("no secret = %v", err)
	}
}

func TestBroadcastsThroughTheAPI(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cf.New(configured)}})
	fake := httpclienttest.New(client).
		Respond("*/broadcast", httpclienttest.JSON(map[string]any{"result": map[string]any{}})).
		Respond("*/publish", httpclienttest.JSON(map[string]any{"error": map[string]any{"code": 102, "message": "unknown channel"}}))
	ctx := client.Context()
	c := cf.From(ctx)

	if err := c.Broadcast(ctx, []string{"orders", "private-u1"}, "OrderShipped", map[string]any{"id": 7, "socket": "x"}); err != nil {
		t.Fatal(err)
	}
	if err := c.Broadcast(ctx, nil, "Nothing", nil); err != nil {
		t.Fatal(err)
	}
	var apiErr *cf.APIError
	if _, err := c.API(ctx, "publish", map[string]any{"channel": "x", "data": map[string]any{}}); !errors.As(err, &apiErr) {
		t.Errorf("publish error = %v", err)
	}

	fake.AssertSentCount(2)
	sent := fake.Sent()[0]
	if sent.URL != "http://127.0.0.1:8000/api/broadcast" || !sent.HasHeader("X-API-Key", "key") {
		t.Errorf("sent = %s", sent.URL)
	}
	var body any
	_ = json.Unmarshal(sent.Body, &body)
	want := map[string]any{"channels": []any{"orders", "private-u1"}, "data": map[string]any{"event": "OrderShipped", "data": map[string]any{"id": float64(7)}}}
	if !reflect.DeepEqual(body, want) {
		t.Errorf("body = %v", body)
	}
}

type User struct {
	ID       int64
	Password string
}

func (u User) AuthIdentifier() string    { return strconv.FormatInt(u.ID, 10) }
func (u User) AuthPassword() string      { return u.Password }
func (u User) AuthRememberToken() string { return "" }

func TestTokenRoute(t *testing.T) {
	client := laraveltest.New(t, laravel.Options{Packages: []laravel.Package{cf.New(configured)}})
	client.WithHeader("Accept", "application/json").Get("/broadcasting/centrifugo-token").AssertStatus(401)
	res := client.ActingAs(&User{ID: 7}).Get("/broadcasting/centrifugo-token").AssertOK()
	var answer struct{ Token string }
	if err := json.Unmarshal([]byte(res.Body), &answer); err != nil || claims(t, answer.Token)["sub"] != "7" {
		t.Errorf("token = %s, %v", res.Body, err)
	}
}
