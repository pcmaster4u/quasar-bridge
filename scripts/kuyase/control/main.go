// Local verification control for the ordinary Bridge executable in kuyase.
package main

import (
	"context"
	"encoding/json/v2"
	"errors"
	"flag"
	"fmt"
	"log"
	"net"
	"net/http"
	"os"
	"os/signal"
	"syscall"
	"time"
)

func main() {
	mode := flag.String("mode", "command", "upstream, catalog, or command")
	listen := flag.String("listen", "127.0.0.1:18444", "Loopback mock upstream address")
	bridge := flag.String("bridge", "http://127.0.0.1:8443", "Loopback Bridge HTTP URL")
	action := flag.String("action", "weather", "E2E scenario name")
	fixtureURL := flag.String("fixtures", "http://127.0.0.1:18444", "Loopback fixtures URL")
	timeout := flag.Duration("timeout", 45*time.Second, "Command deadline")
	flag.Parse()
	ctx, cancel := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer cancel()
	var err error
	switch *mode {
	case "upstream":
		var host string
		host, _, err = net.SplitHostPort(*listen)
		if err == nil {
			err = loopback(host)
		}
		if err == nil {
			s := &http.Server{Addr: *listen, Handler: mockUpstream(), ReadHeaderTimeout: 5 * time.Second}
			context.AfterFunc(ctx, func() { s.Close() })
			log.Printf("mock upstream ready at ws://%s/uni.ws (loopback only)", *listen)
			err = s.ListenAndServe()
			if errors.Is(err, http.ErrServerClosed) {
				err = nil
			}
		}
	case "catalog":
		// The isolated VM maps only the provider catalog name to this loopback fixture.
		catalog := http.NewServeMux()
		catalog.HandleFunc("GET /v1/models", func(w http.ResponseWriter, r *http.Request) {
			if r.Host != "api.openai.com" || r.Header.Get("Authorization") != "Bearer kuyase-subscription" {
				http.Error(w, "invalid fixture credentials", http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"models":[{"slug":"kuyase-fast","display_name":"Быстрая","visibility":"list"},{"slug":"kuyase-deep","display_name":"Рассуждения","visibility":"list"},{"slug":"kuyase-hidden","visibility":"hidden"}]}`)
		})
		srv := &http.Server{Addr: "127.0.0.1:443", Handler: catalog, ReadHeaderTimeout: 5 * time.Second}
		context.AfterFunc(ctx, func() { srv.Close() })
		err = srv.ListenAndServeTLS("catalog.crt", "catalog.key")
		if errors.Is(err, http.ErrServerClosed) {
			err = nil
		}
	case "command":
		ctx, stop := context.WithTimeout(ctx, *timeout)
		defer stop()
		err = scenario(ctx, *bridge, *fixtureURL, *action)
	default:
		err = fmt.Errorf("unknown mode %q", *mode)
	}
	if err != nil {
		log.Fatal(err)
	}
}

func loopback(host string) error {
	if host == "localhost" || net.ParseIP(host).IsLoopback() {
		return nil
	}
	return errors.New("verification control accepts loopback endpoints only")
}

type health struct {
	Status string `json:"status"`
	Mode   string `json:"mode"`
}

func readHealth(ctx context.Context, base string) (health, error) {
	var result health
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, base+"/healthz", nil)
	if err != nil {
		return result, err
	}
	response, err := http.DefaultClient.Do(req)
	if err != nil {
		return result, err
	}
	defer response.Body.Close()
	if response.StatusCode != http.StatusOK {
		return result, fmt.Errorf("health HTTP status %d", response.StatusCode)
	}
	err = json.UnmarshalRead(response.Body, &result)
	if err == nil && (result.Status != "ok" || result.Mode != "hybrid") {
		err = errors.New("expected healthy hybrid Bridge")
	}
	return result, err
}
