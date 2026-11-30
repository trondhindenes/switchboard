// Command loadgen evaluates flags through the relay proxy's OFREP API with
// random users, so the admin system has evaluation data to show.
//
//	go run ./cmd/loadgen -key prod-api-key -flags new-checkout,banner-text -rps 5
package main

import (
	"bytes"
	"encoding/json"
	"flag"
	"fmt"
	"log"
	"math/rand/v2"
	"net/http"
	"strings"
	"time"
)

func main() {
	relay := flag.String("relay", "http://localhost:1031", "relay proxy URL")
	apiKey := flag.String("key", "prod-api-key", "flag set API key")
	flags := flag.String("flags", "new-checkout", "comma-separated flag keys (unknown keys are fine)")
	rps := flag.Float64("rps", 5, "evaluations per second")
	users := flag.Int("users", 500, "number of distinct users")
	duration := flag.Duration("duration", 0, "stop after this long (0 = forever)")
	flag.Parse()

	keys := strings.Split(*flags, ",")
	countries := []string{"NO", "SE", "DK", "DE", "US", "GB"}
	plans := []string{"free", "pro", "team"}
	client := &http.Client{Timeout: 5 * time.Second}
	tick := time.NewTicker(time.Duration(float64(time.Second) / *rps))
	defer tick.Stop()
	var stop <-chan time.Time
	if *duration > 0 {
		stop = time.After(*duration)
	}

	n := 0
	for {
		select {
		case <-stop:
			log.Printf("done: %d evaluations", n)
			return
		case <-tick.C:
		}
		u := rand.IntN(*users)
		domain := "example.com"
		if u%25 == 0 {
			domain = "acme.com"
		}
		ctx := map[string]any{
			"targetingKey": fmt.Sprintf("user-%d", u),
			"email":        fmt.Sprintf("user%d@%s", u, domain),
			"country":      countries[u%len(countries)],
			"plan":         plans[u%len(plans)],
		}
		key := keys[rand.IntN(len(keys))]
		body, _ := json.Marshal(map[string]any{"context": ctx})
		req, _ := http.NewRequest(http.MethodPost, *relay+"/ofrep/v1/evaluate/flags/"+key, bytes.NewReader(body))
		req.Header.Set("Content-Type", "application/json")
		req.Header.Set("Authorization", "Bearer "+*apiKey)
		resp, err := client.Do(req)
		if err != nil {
			log.Printf("evaluate %s: %v", key, err)
			continue
		}
		resp.Body.Close()
		n++
		if n%100 == 0 {
			log.Printf("%d evaluations", n)
		}
	}
}
