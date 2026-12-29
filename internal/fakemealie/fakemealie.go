// Package fakemealie is a made-up Mealie serving the parity fixtures, for the app's tests, scenedump and
// the scripted run against techo5-addon-fake: the routes the add-on reads, the one it writes (a shopping
// item's check, applied and recorded), and knobs to make it slow, fail, refuse the token or send http to
// https. Every request is logged, never with the token.
package fakemealie

import (
	"bytes"
	"encoding/json"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"io/fs"
	"net/http"
	"net/http/httptest"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/test/parity"
)

// Token is the token the fake takes unless told another.
const Token = "fixture-token"

// Request is one request the fake was sent.
type Request struct {
	Method string
	Path   string
	Query  string
	// Auth is whether it carried the token (never what it was); TLS whether it came over https.
	Auth bool
	TLS  bool
	Body string
	At   time.Time
}

func (r Request) String() string {
	q := ""
	if r.Query != "" {
		q = "?" + r.Query
	}
	return fmt.Sprintf("%s %s%s auth=%v %s", r.Method, r.Path, q, r.Auth, r.Body)
}

// Fake is the made-up server.
type Fake struct {
	mu      sync.Mutex
	token   string
	lists   json.RawMessage
	list    map[string]map[string]any // by list id, the list as a document
	plans   []map[string]any
	recipes map[string]json.RawMessage // by slug and by id
	about   json.RawMessage
	// listed is the recipe list by name (recipes.json), favorites the user's (favorites.json).
	listed    []json.RawMessage
	favorites json.RawMessage
	status    map[string]int
	delay     map[string]time.Duration
	redirect  bool
	flaky     int
	log       []Request
	quit      chan struct{}
	once      sync.Once
	// Now is the clock the log is stamped with.
	Now func() time.Time
}

// New is a fake with the parity fixtures, taking token (Token when "").
func New(token string) (*Fake, error) {
	sub, err := fs.Sub(parity.FS, "fixtures")
	if err != nil {
		return nil, err
	}
	return NewFrom(sub, token)
}

// NewFrom is a fake with the fixtures in fsys (lists.json, list-<id>.json, mealplans.json,
// recipe-<slug>.json, recipes.json, favorites.json, about.json), taking token (Token when "").
func NewFrom(fsys fs.FS, token string) (*Fake, error) {
	if token == "" {
		token = Token
	}
	f := &Fake{token: token, list: map[string]map[string]any{}, recipes: map[string]json.RawMessage{},
		status: map[string]int{}, delay: map[string]time.Duration{}, Now: time.Now, quit: make(chan struct{})}
	var err error
	if f.lists, err = fs.ReadFile(fsys, "lists.json"); err != nil {
		return nil, err
	}
	if f.about, err = fs.ReadFile(fsys, "about.json"); err != nil {
		return nil, err
	}
	if f.favorites, err = fs.ReadFile(fsys, "favorites.json"); err != nil {
		return nil, err
	}
	rb, err := fs.ReadFile(fsys, "recipes.json")
	if err != nil {
		return nil, err
	}
	var listed struct {
		Items []json.RawMessage `json:"items"`
	}
	if err := json.Unmarshal(rb, &listed); err != nil {
		return nil, err
	}
	f.listed = listed.Items
	var ls struct {
		Items []struct {
			ID string `json:"id"`
		} `json:"items"`
	}
	if err := json.Unmarshal(f.lists, &ls); err != nil {
		return nil, err
	}
	for _, l := range ls.Items {
		b, err := fs.ReadFile(fsys, "list-"+l.ID+".json")
		if err != nil {
			return nil, err
		}
		var doc map[string]any
		if err := json.Unmarshal(b, &doc); err != nil {
			return nil, err
		}
		f.list[l.ID] = doc
	}
	b, err := fs.ReadFile(fsys, "mealplans.json")
	if err != nil {
		return nil, err
	}
	var plans struct {
		Items []map[string]any `json:"items"`
	}
	if err := json.Unmarshal(b, &plans); err != nil {
		return nil, err
	}
	f.plans = plans.Items
	files, _ := fs.ReadDir(fsys, ".")
	for _, e := range files {
		if !strings.HasPrefix(e.Name(), "recipe-") {
			continue
		}
		b, err := fs.ReadFile(fsys, e.Name())
		if err != nil {
			return nil, err
		}
		var head struct {
			ID   string `json:"id"`
			Slug string `json:"slug"`
		}
		if err := json.Unmarshal(b, &head); err != nil {
			return nil, err
		}
		f.recipes[head.Slug], f.recipes[head.ID] = b, b
	}
	return f, nil
}

// Start serves the fake on a loopback port; Close the returned server when done (Release first lets
// go of requests still waiting out a Delay).
func (f *Fake) Start() *httptest.Server { return httptest.NewServer(f) }

// Release ends every wait a Delay holds a request in, now and after.
func (f *Fake) Release() { f.once.Do(func() { close(f.quit) }) }

// Status makes requests whose path starts with prefix answer code ("" clears every one; 0 clears it).
func (f *Fake) Status(prefix string, code int) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if code == 0 {
		delete(f.status, prefix)
		return
	}
	f.status[prefix] = code
}

// Delay makes requests whose path starts with prefix wait d first (0 clears it).
func (f *Fake) Delay(prefix string, d time.Duration) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if d == 0 {
		delete(f.delay, prefix)
		return
	}
	f.delay[prefix] = d
}

// RedirectHTTPS makes every request answer a redirect to the same address over https.
func (f *Fake) RedirectHTTPS(on bool) {
	f.mu.Lock()
	f.redirect = on
	f.mu.Unlock()
}

// Flaky makes the next n requests answer 500.
func (f *Fake) Flaky(n int) {
	f.mu.Lock()
	f.flaky = n
	f.mu.Unlock()
}

// PlanOn moves the plan so the fixtures' day (parity.Today) falls on day, and every entry keeps its
// place around it: the scripted run and the screenshots show the same plan on whatever day they run.
// The add-on asks for the plan from the device's today, so without it the fixtures' week is past.
func (f *Fake) PlanOn(day time.Time) {
	from := civil(parity.Today)
	days := int(civil(day).Sub(from).Hours() / 24)
	f.mu.Lock()
	defer f.mu.Unlock()
	for _, e := range f.plans {
		for _, k := range []string{"date", "endDate"} {
			s, _ := e[k].(string)
			d, err := time.Parse(time.DateOnly, s)
			if err != nil {
				continue
			}
			e[k] = d.AddDate(0, 0, days).Format(time.DateOnly)
		}
	}
}

// civil is t's calendar day, as midnight UTC, so two of them are whole days apart whatever t's zone.
func civil(t time.Time) time.Time {
	return time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, time.UTC)
}

// Log is every request so far.
func (f *Fake) Log() []Request {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Request(nil), f.log...)
}

// Writes is the bodies of the item PUTs so far.
func (f *Fake) Writes() []string {
	var out []string
	for _, r := range f.Log() {
		if r.Method == http.MethodPut {
			out = append(out, r.Body)
		}
	}
	return out
}

// Count is how many requests had a path starting with prefix.
func (f *Fake) Count(method, prefix string) int {
	n := 0
	for _, r := range f.Log() {
		if r.Method == method && strings.HasPrefix(r.Path, prefix) {
			n++
		}
	}
	return n
}

func (f *Fake) knobs(path string) (code int, wait time.Duration, redirect bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	best := -1
	for p, c := range f.status {
		if strings.HasPrefix(path, p) && len(p) > best {
			code, best = c, len(p)
		}
	}
	best = -1
	for p, d := range f.delay {
		if strings.HasPrefix(path, p) && len(p) > best {
			wait, best = d, len(p)
		}
	}
	if code == 0 && f.flaky > 0 {
		f.flaky--
		code = http.StatusInternalServerError
	}
	return code, wait, f.redirect
}

// ServeHTTP answers as Mealie would.
func (f *Fake) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	body, _ := io.ReadAll(io.LimitReader(r.Body, 1<<20))
	auth := r.Header.Get("Authorization")
	f.mu.Lock()
	f.log = append(f.log, Request{Method: r.Method, Path: r.URL.Path, Query: r.URL.RawQuery, Auth: auth != "",
		TLS: r.TLS != nil, Body: string(body), At: f.Now()})
	f.mu.Unlock()

	code, wait, redirect := f.knobs(r.URL.Path)
	if wait > 0 {
		select {
		case <-time.After(wait):
		case <-r.Context().Done():
			return
		case <-f.quit:
			http.Error(w, `{"detail":"stopped"}`, http.StatusServiceUnavailable)
			return
		}
	}
	if redirect && r.TLS == nil {
		http.Redirect(w, r, "https://"+r.Host+r.URL.RequestURI(), http.StatusMovedPermanently)
		return
	}
	if code != 0 {
		http.Error(w, `{"detail":"made up"}`, code)
		return
	}
	path := r.URL.Path
	if strings.HasPrefix(path, "/api/media/") {
		f.media(w, path)
		return
	}
	if path == "/api/app/about" {
		writeJSON(w, f.about)
		return
	}
	if auth != "Bearer "+f.token {
		http.Error(w, `{"detail":"Not authenticated"}`, http.StatusUnauthorized)
		return
	}
	switch {
	case path == "/api/households/shopping/lists" && r.Method == http.MethodGet:
		writeJSON(w, f.lists)
	case strings.HasPrefix(path, "/api/households/shopping/lists/") && r.Method == http.MethodGet:
		f.mu.Lock()
		doc, ok := f.list[strings.TrimPrefix(path, "/api/households/shopping/lists/")]
		var b []byte
		if ok {
			b, _ = json.Marshal(doc)
		}
		f.mu.Unlock()
		if !ok {
			http.NotFound(w, r)
			return
		}
		writeJSON(w, b)
	case path == "/api/households/shopping/items" && r.Method == http.MethodPut:
		f.put(w, body)
	case strings.HasPrefix(path, "/api/households/shopping/items/") && r.Method == http.MethodGet:
		f.item(w, r, strings.TrimPrefix(path, "/api/households/shopping/items/"))
	case path == "/api/households/mealplans" && r.Method == http.MethodGet:
		f.mealplans(w, r)
	case path == "/api/recipes" && r.Method == http.MethodGet:
		f.recipeList(w, r)
	case path == "/api/users/self/favorites" && r.Method == http.MethodGet:
		writeJSON(w, f.favorites)
	case strings.HasPrefix(path, "/api/recipes/") && r.Method == http.MethodGet:
		f.mu.Lock()
		b, ok := f.recipes[strings.TrimPrefix(path, "/api/recipes/")]
		f.mu.Unlock()
		if !ok {
			http.Error(w, `{"detail":"Not found"}`, http.StatusNotFound)
			return
		}
		writeJSON(w, b)
	default:
		http.NotFound(w, r)
	}
}

func writeJSON(w http.ResponseWriter, b []byte) {
	w.Header().Set("Content-Type", "application/json")
	_, _ = w.Write(b)
}

// put applies a PUT of items: each replaces the item of its id in its list.
func (f *Fake) put(w http.ResponseWriter, body []byte) {
	var items []map[string]any
	if err := json.Unmarshal(body, &items); err != nil {
		http.Error(w, `{"detail":"bad body"}`, http.StatusUnprocessableEntity)
		return
	}
	f.mu.Lock()
	for _, it := range items {
		for _, doc := range f.list {
			arr, _ := doc["listItems"].([]any)
			for i, old := range arr {
				if o, ok := old.(map[string]any); ok && o["id"] == it["id"] {
					arr[i] = it
				}
			}
		}
	}
	f.mu.Unlock()
	writeJSON(w, []byte(`{"createdItems":[],"updatedItems":[],"deletedItems":[]}`))
}

// item answers one item by its id, from whichever list holds it.
func (f *Fake) item(w http.ResponseWriter, r *http.Request, id string) {
	f.mu.Lock()
	var b []byte
	for _, doc := range f.list {
		arr, _ := doc["listItems"].([]any)
		for _, it := range arr {
			if o, ok := it.(map[string]any); ok && o["id"] == id {
				b, _ = json.Marshal(o)
			}
		}
	}
	f.mu.Unlock()
	if b == nil {
		http.Error(w, `{"detail":"Not found"}`, http.StatusNotFound)
		return
	}
	writeJSON(w, b)
}

// mealplans answers the entries from start_date to end_date, and the week's when asked for.
func (f *Fake) mealplans(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	from, to := q.Get("start_date"), q.Get("end_date")
	weeks := q.Get("include_week_entries") == "true"
	f.mu.Lock()
	var out []map[string]any
	for _, e := range f.plans {
		date, _ := e["date"].(string)
		end, _ := e["endDate"].(string)
		week := end != "" && end != date
		switch {
		case week && !weeks:
			continue
		case week && (end < from || date > to):
			continue
		case !week && (date < from || date > to):
			continue
		}
		out = append(out, e)
	}
	f.mu.Unlock()
	sort.SliceStable(out, func(i, j int) bool { return fmt.Sprint(out[i]["date"]) < fmt.Sprint(out[j]["date"]) })
	b, _ := json.Marshal(map[string]any{"page": 1, "perPage": -1, "total": len(out), "totalPages": 1, "items": out})
	writeJSON(w, b)
}

// recipeList answers one page of the recipe list.
func (f *Fake) recipeList(w http.ResponseWriter, r *http.Request) {
	page, _ := strconv.Atoi(r.URL.Query().Get("page"))
	per, _ := strconv.Atoi(r.URL.Query().Get("perPage"))
	n := len(f.listed)
	from, to := 0, n
	if per > 0 {
		from = min(max(page-1, 0)*per, n)
		to = min(from+per, n)
	}
	b, _ := json.Marshal(map[string]any{"page": max(page, 1), "per_page": per, "total": n, "items": f.listed[from:to]})
	writeJSON(w, b)
}

// media serves a recipe's picture: the native fixtures' gradient for a thumbnail, a larger one for the
// other sizes. Mealie serves WebP; a PNG at the same address is read the same way by the add-on.
func (f *Fake) media(w http.ResponseWriter, path string) {
	w.Header().Set("Content-Type", "image/png")
	if strings.Contains(path, "tiny-original") {
		_, _ = w.Write(parity.Picture())
		return
	}
	_, _ = w.Write(Photo(960, 540))
}

// Photo is a made-up recipe photo, a w by h gradient PNG.
func Photo(w, h int) []byte {
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := range h {
		for x := range w {
			img.SetRGBA(x, y, color.RGBA{uint8(200 * x / w), uint8(120 + 100*y/h), 60, 255})
		}
	}
	var buf bytes.Buffer
	_ = png.Encode(&buf, img)
	return buf.Bytes()
}
