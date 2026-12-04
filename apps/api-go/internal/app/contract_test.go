package app_test

import (
	"bytes"
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"mime/multipart"
	"net/http"
	"net/http/httptest"
	"net/textproto"
	"os"
	"reflect"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/app"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/dictionary"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/llm"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet"
	"github.com/JohnCarl-30/auto-learn/apps/api-go/internal/wordnet/wordnettest"
)

// The contract recorded from the Hono API in apps/api, replayed here. See
// contract/README.md for what a case is and how the file is recorded.
const fixturesPath = "../../../../contract/fixtures.json"

// Every variable any case sets. Cleared for each case so one cannot leak
// into the next, or in from the machine running the tests.
var caseEnv = []string{
	"WEB_ORIGIN", "API_JWT_SECRET", "REQUIRE_SIGN_IN", "ELEVENLABS_API_KEY",
	"ELEVENLABS_VOICE_ID", "VOICE_STUDIO_URL", "OLLAMA_MODEL", "REDIS_URL",
}

// The only response headers that are part of the contract.
var contractHeaders = []string{
	"content-type", "cache-control", "retry-after", "x-accel-buffering",
	"access-control-allow-origin", "access-control-allow-methods",
	"access-control-allow-headers", "vary",
}

type fixtureFile struct {
	Cases []contractCase `json:"cases"`
}

type contractCase struct {
	Name  string            `json:"name"`
	Env   map[string]string `json:"env"`
	Model json.RawMessage   `json:"model"`
	// What the Free Dictionary answers about pronunciation, if reachable.
	Pronunciation json.RawMessage `json:"pronunciation"`
	Steps         []struct {
		Request  requestSpec  `json:"request"`
		Repeat   int          `json:"repeat"`
		Response responseSpec `json:"response"`
	} `json:"steps"`
}

type requestSpec struct {
	Method  string            `json:"method"`
	Path    string            `json:"path"`
	Headers map[string]string `json:"headers"`
	Bearer  *struct {
		Secret           string `json:"secret"`
		Subject          string `json:"subject"`
		Issuer           string `json:"issuer"`
		Audience         string `json:"audience"`
		ExpiresInSeconds *int   `json:"expiresInSeconds"`
	} `json:"bearer"`
	JSON   json.RawMessage `json:"json"`
	Filler *int            `json:"filler"`
	Raw    *struct {
		ContentType string `json:"contentType"`
		Body        string `json:"body"`
	} `json:"raw"`
	Multipart *struct {
		Field       string  `json:"field"`
		Filename    string  `json:"filename"`
		ContentType string  `json:"contentType"`
		Bytes       int     `json:"bytes"`
		Value       *string `json:"value"`
	} `json:"multipart"`
}

type responseSpec struct {
	Status  int               `json:"status"`
	Headers map[string]string `json:"headers"`
	JSON    json.RawMessage   `json:"json"`
	Lines   []json.RawMessage `json:"lines"`
	Text    *string           `json:"text"`
}

func TestContract(t *testing.T) {
	raw, err := os.ReadFile(fixturesPath)
	if err != nil {
		t.Fatalf("reading the contract: %v", err)
	}
	var fixtures fixtureFile
	if err := json.Unmarshal(raw, &fixtures); err != nil {
		t.Fatalf("parsing the contract: %v", err)
	}
	if len(fixtures.Cases) == 0 {
		t.Fatal("the contract has no cases")
	}

	for _, c := range fixtures.Cases {
		t.Run(c.Name, func(t *testing.T) { playCase(t, c) })
	}
}

// usesDictionary reports whether a case asks WordNet anything. Only those
// need the database, so only those are skipped on a machine without it.
func usesDictionary(c contractCase) bool {
	if c.Model == nil {
		return false
	}
	for _, step := range c.Steps {
		path := step.Request.Path
		if strings.HasPrefix(path, "/card") || strings.HasSuffix(path, "/word") {
			return true
		}
	}
	return false
}

var (
	openWordNet sync.Once
	wordNet     *wordnet.DB
	wordNetErr  error
)

// senses opens WordNet once for every case that needs it.
func senses(t *testing.T) dictionary.Senses {
	dir := wordnettest.Dir(t)
	openWordNet.Do(func() { wordNet, wordNetErr = wordnet.Open(dir) })
	if wordNetErr != nil {
		t.Fatalf("opening WordNet: %v", wordNetErr)
	}
	return wordNet
}

func playCase(t *testing.T, c contractCase) {
	for _, name := range caseEnv {
		t.Setenv(name, "")
	}
	for name, value := range c.Env {
		t.Setenv(name, value)
	}

	model := newFakeModel(t, c)
	var words *dictionary.Service
	if usesDictionary(c) {
		words = dictionary.New(senses(t))
		words.PronounceFrom(dictionary.FreeDictionaryURL, &http.Client{Transport: model})
	}

	// A fresh app per case, so later steps see only this case's earlier ones.
	server := httptest.NewServer(app.New(app.Config{
		WebOrigin:  os.Getenv("WEB_ORIGIN"),
		Model:      &llm.Client{HTTP: &http.Client{Transport: model}, Getenv: model.env},
		Dictionary: words,
	}))
	defer server.Close()
	defer func() {
		if len(model.unanswered) > 0 {
			t.Errorf("calls no stub answered: %v", model.unanswered)
		}
		if left := model.leftover(); len(left) > 0 {
			t.Errorf("stubs nothing asked for: %v", left)
		}
	}()

	// What each step answered, before normalising: where a later step finds
	// an id it has to send back.
	var answers []any

	for i, step := range c.Steps {
		repeat := max(step.Repeat, 1)
		for n := range repeat {
			label := fmt.Sprintf("step %d (%s %s)", i, step.Request.Method, step.Request.Path)
			status, headers, body := send(t, server.URL, step.Request, answers)

			if n == 0 {
				var answered any
				if strings.Contains(headers.Get("Content-Type"), "application/json") {
					_ = json.Unmarshal(body, &answered)
				}
				answers = append(answers, answered)
			}

			want := step.Response
			if status != want.Status {
				t.Errorf("%s: status %d, want %d\nbody: %s", label, status, want.Status, body)
			}
			for _, name := range contractHeaders {
				got := strings.Join(headers.Values(name), ", ")
				if got != want.Headers[name] {
					t.Errorf("%s: header %s = %q, want %q", label, name, got, want.Headers[name])
				}
			}
			compareBody(t, label, normalise(body), want)
		}
	}
}

func compareBody(t *testing.T, label string, body []byte, want responseSpec) {
	t.Helper()
	switch {
	case want.JSON != nil:
		if !sameJSON(body, want.JSON) {
			t.Errorf("%s: body\n got: %s\nwant: %s", label, body, want.JSON)
		}
	case want.Lines != nil:
		lines := bytes.Split(bytes.TrimSpace(body), []byte("\n"))
		if len(lines) != len(want.Lines) {
			t.Errorf("%s: %d lines, want %d\n got: %s", label, len(lines), len(want.Lines), body)
			return
		}
		for i, line := range lines {
			if !sameJSON(line, want.Lines[i]) {
				t.Errorf("%s: line %d\n got: %s\nwant: %s", label, i, line, want.Lines[i])
			}
		}
	default:
		text := ""
		if want.Text != nil {
			text = *want.Text
		}
		if string(body) != text {
			t.Errorf("%s: body %q, want %q", label, body, text)
		}
	}
}

// sameJSON compares values, not bytes: key order and number formatting are
// not part of the contract.
func sameJSON(got, want []byte) bool {
	var g, w any
	if json.Unmarshal(got, &g) != nil || json.Unmarshal(want, &w) != nil {
		return false
	}
	return reflect.DeepEqual(g, w)
}

var (
	uuidPattern      = regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-4[0-9a-f]{3}-[89ab][0-9a-f]{3}-[0-9a-f]{12}`)
	timestampPattern = regexp.MustCompile(`\d{4}-\d{2}-\d{2}T\d{2}:\d{2}:\d{2}\.\d{3}Z`)
)

// normalise replaces what differs from run to run with what it is, exactly as
// the recorder does.
func normalise(body []byte) []byte {
	body = uuidPattern.ReplaceAll(body, []byte("<uuid>"))
	return timestampPattern.ReplaceAll(body, []byte("<timestamp>"))
}

func send(t *testing.T, base string, spec requestSpec, answers []any) (int, http.Header, []byte) {
	t.Helper()

	var body io.Reader
	contentType := ""

	switch {
	case spec.JSON != nil:
		var value any
		if err := json.Unmarshal(spec.JSON, &value); err != nil {
			t.Fatalf("case body: %v", err)
		}
		encoded, _ := json.Marshal(resolveRefs(t, value, answers))
		body, contentType = bytes.NewReader(encoded), "application/json"
	case spec.Filler != nil:
		encoded, _ := json.Marshal(map[string]string{"filler": strings.Repeat("a", *spec.Filler)})
		body, contentType = bytes.NewReader(encoded), "application/json"
	case spec.Raw != nil:
		body, contentType = strings.NewReader(spec.Raw.Body), spec.Raw.ContentType
	case spec.Multipart != nil:
		var buffer bytes.Buffer
		form := multipart.NewWriter(&buffer)
		if part := spec.Multipart; part.Value != nil {
			_ = form.WriteField(part.Field, *part.Value)
		} else {
			header := textproto.MIMEHeader{}
			header.Set("Content-Disposition", fmt.Sprintf(`form-data; name=%q; filename=%q`, part.Field, part.Filename))
			header.Set("Content-Type", part.ContentType)
			file, _ := form.CreatePart(header)
			_, _ = file.Write(make([]byte, part.Bytes))
		}
		_ = form.Close()
		body, contentType = &buffer, form.FormDataContentType()
	}

	request, err := http.NewRequest(spec.Method, base+spec.Path, body)
	if err != nil {
		t.Fatalf("building the request: %v", err)
	}
	if contentType != "" {
		request.Header.Set("Content-Type", contentType)
	}
	for name, value := range spec.Headers {
		request.Header.Set(name, value)
	}
	if b := spec.Bearer; b != nil {
		ttl := 300
		if b.ExpiresInSeconds != nil {
			ttl = *b.ExpiresInSeconds
		}
		request.Header.Set("Authorization", "Bearer "+mintToken(b.Secret, b.Subject, b.Issuer, b.Audience, ttl))
	}

	response, err := http.DefaultClient.Do(request)
	if err != nil {
		t.Fatalf("%s %s: %v", spec.Method, spec.Path, err)
	}
	defer response.Body.Close()
	answer, _ := io.ReadAll(response.Body)
	return response.StatusCode, response.Header, answer
}

// resolveRefs fills "$N.path.to.value" strings in from what step N answered.
func resolveRefs(t *testing.T, value any, answers []any) any {
	switch v := value.(type) {
	case string:
		if !regexp.MustCompile(`^\$\d+\.`).MatchString(v) {
			return v
		}
		parts := strings.Split(v[1:], ".")
		step, _ := strconv.Atoi(parts[0])
		if step >= len(answers) {
			t.Fatalf("%s refers to a step that has not run", v)
		}
		found := answers[step]
		for _, key := range parts[1:] {
			switch node := found.(type) {
			case map[string]any:
				found = node[key]
			case []any:
				index, err := strconv.Atoi(key)
				if err != nil || index >= len(node) {
					t.Fatalf("%s is not there", v)
				}
				found = node[index]
			default:
				t.Fatalf("%s is not there", v)
			}
		}
		if found == nil {
			t.Fatalf("%s is not there", v)
		}
		return found
	case []any:
		for i := range v {
			v[i] = resolveRefs(t, v[i], answers)
		}
	case map[string]any:
		for key := range v {
			v[key] = resolveRefs(t, v[key], answers)
		}
	}
	return value
}

// mintToken signs what the web app would: an HS256 token, with only the
// claims the case names.
func mintToken(secret, subject, issuer, audience string, ttlSeconds int) string {
	now := time.Now().Unix()
	claims := map[string]any{"iat": now, "exp": now + int64(ttlSeconds)}
	if subject != "" {
		claims["sub"] = subject
	}
	if issuer != "" {
		claims["iss"] = issuer
	}
	if audience != "" {
		claims["aud"] = audience
	}

	encode := func(v any) string {
		b, _ := json.Marshal(v)
		return base64.RawURLEncoding.EncodeToString(b)
	}
	signing := encode(map[string]string{"alg": "HS256", "typ": "JWT"}) + "." + encode(claims)
	mac := hmac.New(sha256.New, []byte(secret))
	mac.Write([]byte(signing))
	return signing + "." + base64.RawURLEncoding.EncodeToString(mac.Sum(nil))
}
