// Command fakemealie serves the parity fixtures as a made-up Mealie, for a scripted run of the add-on
// against techo5-addon-fake: no real server and no real token is involved. Every request is printed.
//
//	fakemealie [-addr :9925] [-token fixture-token] [-today now|fixtures|2026-11-23] [-delay /api/recipes=6s]
//	           [-status /api/households/mealplans=500] [-https]
package main

import (
	"flag"
	"fmt"
	"log"
	"net/http"
	"os"
	"strconv"
	"strings"
	"time"

	"github.com/nachtschatt3n/techo5-mealie/internal/fakemealie"
)

type pairs []string

func (p *pairs) String() string     { return strings.Join(*p, ",") }
func (p *pairs) Set(v string) error { *p = append(*p, v); return nil }

func main() {
	addr := flag.String("addr", "127.0.0.1:9925", "where to listen")
	token := flag.String("token", fakemealie.Token, "the token it takes")
	https := flag.Bool("https", false, "answer every request with a redirect to https")
	today := flag.String("today", "now", "the day the fixtures' plan is moved to: now, fixtures (as written) or YYYY-MM-DD")
	var delays, statuses pairs
	flag.Var(&delays, "delay", "PATH_PREFIX=DURATION, repeatable")
	flag.Var(&statuses, "status", "PATH_PREFIX=CODE, repeatable")
	flag.Parse()

	f, err := fakemealie.New(*token)
	if err != nil {
		log.Fatal(err)
	}
	switch *today {
	case "fixtures":
	case "now":
		f.PlanOn(time.Now())
	default:
		day, err := time.Parse(time.DateOnly, *today)
		if err != nil {
			log.Fatalf("-today %s: %v", *today, err)
		}
		f.PlanOn(day)
	}
	for _, d := range delays {
		p, v, _ := strings.Cut(d, "=")
		dur, err := time.ParseDuration(v)
		if err != nil {
			log.Fatalf("-delay %s: %v", d, err)
		}
		f.Delay(p, dur)
	}
	for _, s := range statuses {
		p, v, _ := strings.Cut(s, "=")
		code, err := strconv.Atoi(v)
		if err != nil {
			log.Fatalf("-status %s: %v", s, err)
		}
		f.Status(p, code)
	}
	f.RedirectHTTPS(*https)
	h := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		f.ServeHTTP(w, r)
		log := f.Log()
		fmt.Fprintln(os.Stdout, "fakemealie:", log[len(log)-1])
	})
	fmt.Fprintln(os.Stdout, "fakemealie: listening on", *addr)
	log.Fatal(http.ListenAndServe(*addr, h))
}
