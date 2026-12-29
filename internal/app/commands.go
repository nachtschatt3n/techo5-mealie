package app

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	api "github.com/HuskerMinion/techo5/echod/pkg/addonapi"

	"github.com/nachtschatt3n/techo5-mealie/internal/mealie"
	"github.com/nachtschatt3n/techo5-mealie/internal/model"
	"github.com/nachtschatt3n/techo5-mealie/internal/text"
)

// ShowAnswer is what show says, as the native meals_show does: the view put up and the name of the
// recipe or the list on it. The reply's text is it as compact JSON.
type ShowAnswer struct {
	Page  string `json:"page"`
	Title string `json:"title"`
}

// StepAnswer is what step says: the page now on the screen (0 the overview), how many steps, the
// step's words.
type StepAnswer struct {
	Step int    `json:"step"`
	Of   int    `json:"of"`
	Text string `json:"text"`
}

// ErrTimerRefused is a step's timer the device would not start (eight already running, eight started
// in a row, or another refusal): the add-on's own words, as native has no such case.
const ErrTimerRefused = "mealie: the device did not start the timer"

// command is one of the add-on's commands, from Home Assistant.
func (a *App) command(c api.CommandEvent) {
	conn := a.conn
	reply := func(ok bool, words string) {
		if c.Call == 0 || conn != a.conn {
			// A command of a connection that has since ended: its call is not the new daemon's.
			return
		}
		ctx, cancel := a.ctx(2 * time.Second)
		defer cancel()
		if err := a.host.ReplyCommand(ctx, c.Call, ok, words); err != nil {
			a.opt.Log.Warn("mealie: a reply was refused", "err", err)
		}
	}
	fail := func(words string) { reply(false, words) }
	arg := func(k string) string { s, _ := c.Args[k].(string); return s }
	if !a.screen || !a.m.Config().Set() {
		fail(ErrNotSetUp)
		return
	}
	switch c.Command {
	case "show":
		a.show(strings.ToLower(strings.TrimSpace(arg("page"))), strings.TrimSpace(arg("recipe")), reply)
	case "step":
		a.step(strings.ToLower(strings.TrimSpace(arg("step"))), reply)
	default:
		fail(fmt.Sprintf("mealie: unknown command %q", c.Command))
	}
}

// show is the show command (meals_show): the view put up, the page brought up, the answer once
// Mealie has said the name, within CommandWait.
func (a *App) show(page, recipe string, reply func(bool, string)) {
	switch page {
	case "shopping", "plan", "recipes", "today", "recipe", "cooking":
	default:
		reply(false, fmt.Sprintf("mealie: unknown page %q", page))
		return
	}
	if page == "recipe" && recipe == "" {
		reply(false, ErrNeedsName)
		return
	}
	answer := func(ans ShowAnswer) {
		ans.Title = text.Clean(ans.Title, false)
		reply(true, showJSON(ans))
	}
	conn := a.conn
	a.nav++
	nav := a.nav
	// moved is whether a later show, or a tap, has put the page elsewhere since this command came: what
	// lands after that answers, but leaves the page as it is.
	moved := func() bool { return nav != a.nav }
	// open brings the page up for this command, unless the connection it came on has ended.
	open := func() {
		if conn == a.conn {
			a.open()
		}
	}
	m := a.m
	m.Touched()
	cl := m.Config().Client()
	gen := m.Gen()
	switch page {
	case "shopping":
		m.SetView(model.Shopping)
		open()
		pick := m.ListPick()
		fallback := text.T(a.lang, "meals_shopping_list")
		a.spawnFor(conn, func() func() {
			ctx, cancel := a.ctx(a.opt.CommandWait)
			defer cancel()
			lists, err := cl.Lists(ctx)
			return func() {
				title := ""
				if l, ok := model.ChooseList(lists, pick); err == nil && ok {
					if title = strings.TrimSpace(l.Name); title == "" {
						title = fallback
					}
				}
				answer(ShowAnswer{Page: "shopping", Title: title})
			}
		})
	case "plan":
		m.SetView(model.Plan)
		open()
		answer(ShowAnswer{Page: "plan"})
	case "recipes":
		m.SetView(model.Recipes)
		m.Search(recipe != "", recipe)
		open()
		answer(ShowAnswer{Page: "recipes"})
	case "recipe":
		a.spawnFor(conn, func() func() {
			ctx, cancel := a.ctx(a.opt.CommandWait)
			defer cancel()
			r, err := cl.Recipe(ctx, recipe)
			return func() {
				switch {
				case errorsIs(err, mealie.ErrNotFound):
					reply(false, fmt.Sprintf("mealie: Mealie has no recipe %q", recipe))
					return
				case err != nil || gen != m.Gen():
					// Opened all the same: the page says what it could not load. Only the name is missing.
					if !moved() {
						m.OpenRecipe(recipe, 1)
					}
					r.Name = ""
				case !moved():
					m.OpenLoaded(r, recipe, 1)
				}
				if !moved() {
					open()
				}
				answer(ShowAnswer{Page: "cooking", Title: r.Name})
			}
		})
	case "cooking":
		if slug, ok := m.Remembered(); ok {
			scale := 1.0
			if c := m.Open(); c != nil {
				scale = c.Scale()
			}
			m.OpenRecipe(slug, scale)
			open()
			if c := m.Open(); c != nil {
				answer(ShowAnswer{Page: "cooking", Title: c.Recipe.Name})
				return
			}
			a.spawnFor(conn, func() func() {
				ctx, cancel := a.ctx(a.opt.CommandWait)
				defer cancel()
				r, err := cl.Recipe(ctx, slug)
				return func() {
					if err != nil || gen != m.Gen() {
						r.Name = ""
					}
					answer(ShowAnswer{Page: "cooking", Title: r.Name})
				}
			})
			return
		}
		fallthrough
	case "today":
		now := a.now().In(a.opt.Loc)
		a.spawnFor(conn, func() func() {
			ctx, cancel := a.ctx(a.opt.CommandWait)
			defer cancel()
			entries, err := cl.Plan(ctx, now, now, false)
			return func() {
				if err != nil || gen != m.Gen() {
					// Read from settings since replaced (another server) is not today's of these.
					if err != nil {
						a.opt.Log.Warn("mealie: the day's plan could not be read", "kind", model.ProblemOf(err))
					}
					reply(false, ErrNoToday)
					return
				}
				e, ok := model.Tonight(entries)
				if !ok {
					if !moved() {
						m.SetView(model.Plan)
						open()
					}
					answer(ShowAnswer{Page: "plan"})
					return
				}
				if !moved() {
					m.OpenRecipe(e.Recipe.Slug, e.StartScale())
					open()
				}
				answer(ShowAnswer{Page: "cooking", Title: e.Name()})
			}
		})
	}
}

// step is the step command (meals_step): only for the recipe on the Cooking view of the page in view.
func (a *App) step(step string, reply func(bool, string)) {
	m := a.m
	c := m.Cooking()
	if c == nil {
		reply(false, ErrNotCooked)
		return
	}
	switch step {
	case "next":
		c.Next()
	case "back":
		c.Back()
	case "first":
		c.Go(1)
	case "overview":
		c.Go(0)
	case "timer":
		pills := c.Pills()
		if len(pills) == 0 {
			reply(false, ErrNoTimer)
			return
		}
		started := false
		for i, p := range pills {
			if p.Started.IsZero() {
				if t, ok := m.StepTimer(i); ok {
					if err := a.startTimer(t); err != nil {
						reply(false, ErrTimerRefused)
						return
					}
					started = true
				}
				break
			}
		}
		if !started {
			reply(false, ErrRunning)
			return
		}
	default:
		n, err := strconv.Atoi(step)
		if err != nil {
			reply(false, fmt.Sprintf("mealie: unknown step %q", step))
			return
		}
		if of := c.Steps(); n < 1 || n > of {
			reply(false, fmt.Sprintf("mealie: step %d is not in this recipe, which has %d", n, of))
			return
		}
		c.Go(n)
	}
	// A voice asking for a step is somebody using the screen: the keep-awake cap starts again. The page
	// is in view already (step needs it); a screen that may have dimmed (no awake hold: keep-awake off,
	// or its 3 h cap ran out) is lit with screen.open, at most once per ScreenOpenEvery so that repeated
	// "next step" never runs into the daemon's limit (a refusal there is a strike).
	m.Touched()
	if now := a.now(); a.awake == "" && (a.stepOpenAt.IsZero() || now.Sub(a.stepOpenAt) >= api.ScreenOpenEvery) {
		a.stepOpenAt = now
		a.open()
	}
	reply(true, stepJSON(StepAnswer{Step: c.Step(), Of: c.Steps(), Text: mealie.Plain(c.Text())}))
}

// compact is v as compact JSON, without HTML escaping, so `| from_json` gives back the native object.
func compact(v any) string {
	var b bytes.Buffer
	e := json.NewEncoder(&b)
	e.SetEscapeHTML(false)
	_ = e.Encode(v)
	return strings.TrimSuffix(b.String(), "\n")
}

// stepJSON is the step's answer, its words cut so the whole is within the daemon's 1024 characters.
func stepJSON(s StepAnswer) string { return fit(&s.Text, func() string { return compact(s) }) }

// showJSON is show's answer, the name cut so the whole is within the daemon's 1024 characters: a
// longer answer is refused, and Home Assistant waits out its call for nothing.
func showJSON(s ShowAnswer) string { return fit(&s.Title, func() string { return compact(s) }) }

// fit cuts *words, ending them in "…", until out (the answer with them) is within api.MaxAnswer
// characters, and is that answer.
func fit(words *string, out func() string) string {
	o := out()
	for utf8.RuneCountInString(o) > api.MaxAnswer && *words != "" {
		r := []rune(*words)
		keep := len(r) - (utf8.RuneCountInString(o) - api.MaxAnswer) - 1
		*words = ""
		if keep > 0 {
			*words = strings.TrimSpace(string(r[:keep])) + "…"
		}
		o = out()
	}
	return o
}

// test is the setup page's Test (settings.test): the native card's status lines, within 10 s.
func (a *App) test(t api.SettingsTest) {
	str := func(k string) string { s, _ := t.Values[k].(string); return strings.TrimSpace(s) }
	token := str("token")
	if token == "" {
		token = a.m.Config().Token // an empty secret is the one saved
	}
	addr := str("address")
	// The reply is dropped when the connection has ended meanwhile: its call is not the new daemon's.
	a.spawnFor(a.conn, func() func() {
		ok, words := Status(context.Background(), addr, token)
		return func() {
			ctx, cancel := a.ctx(2 * time.Second)
			defer cancel()
			_ = a.host.ReplyTest(ctx, t.Call, ok, truncate(words, api.MaxTestAnswer))
		}
	})
}

// NoCertificate is what Test says of an https server whose certificate the device does not accept: the
// usual one is a certificate the server signed itself, which Go's checks (the device's) never take.
const NoCertificate = "reachable, but its https certificate is not accepted (a self-signed one never is)"

// Status is what the setup card says of an address and a token (setup/mealie.go mealieStatus): the
// version read without the token, then the token tried on one shopping list.
func Status(ctx context.Context, addr, token string) (bool, string) {
	if addr == "" {
		return false, "add the Mealie address"
	}
	u, err := mealie.ParseURL(addr)
	if err != nil {
		return false, "the address: " + err.Error()
	}
	ctx, cancel := context.WithTimeout(ctx, 8*time.Second)
	defer cancel()
	c := mealie.Client{URL: u, Token: token}
	version, err := c.About(ctx)
	switch {
	case errorsIs(err, mealie.ErrUseHTTPS):
		return false, "use the https address"
	case errorsIs(err, mealie.ErrCertificate):
		return false, NoCertificate
	case err != nil:
		return false, "not reachable"
	case mealie.TooOld(version):
		return false, fmt.Sprintf("Mealie %s is too old: this needs Mealie 2.0 or later", version)
	}
	name := "Mealie"
	if version != "" {
		name += " " + version
	}
	if token == "" {
		return false, name + ", reachable: add a token"
	}
	switch err := c.Check(ctx); {
	case errorsIs(err, mealie.ErrToken):
		return false, "reachable, but it refused the token"
	case errorsIs(err, mealie.ErrNotMealie):
		return false, "reachable, but with the token it answers with something else than Mealie (a sign-in page in front of it?)"
	case errorsIs(err, mealie.ErrUseHTTPS):
		return false, "use the https address"
	case errorsIs(err, mealie.ErrCertificate):
		return false, NoCertificate
	case err != nil:
		return false, "not reachable"
	}
	return true, name + ", signed in"
}
