package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"log"
	"os"
	"time"

	"github.com/kondratjev/fitdays-mcp-go/internal/fitdays"
	"github.com/kondratjev/fitdays-mcp-go/internal/httpx"
)

func main() {
	log.SetOutput(os.Stderr)
	out := flag.String("out", "", "write raw sync JSON to this file instead of stdout")
	days := flag.Int("days", 2200, "history window in days")
	flag.Parse()

	creds, sess, err := probeCredentials()
	if err != nil {
		log.Fatal(err)
	}
	client := fitdays.NewClient(httpx.New(), creds, sess)
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Minute)
	defer cancel()
	if _, err := client.Login(ctx); err != nil {
		log.Fatal(err)
	}
	snapshot, _, err := client.Sync(ctx, *days)
	if err != nil {
		log.Fatal(err)
	}
	data, err := json.MarshalIndent(snapshot.Raw, "", "  ")
	if err != nil {
		log.Fatal(err)
	}
	if *out == "" {
		fmt.Println(string(data))
		return
	}
	if err := os.WriteFile(*out, append(data, '\n'), 0o600); err != nil {
		log.Fatal(err)
	}
	log.Printf("wrote %s", *out)
}

// probeCredentials reads the probe account from the environment and derives
// the digests the selected backend requires.
func probeCredentials() (fitdays.Credentials, fitdays.Session, error) {
	email, password := os.Getenv("FITDAYS_EMAIL"), os.Getenv("FITDAYS_PASSWORD")
	if email == "" || password == "" {
		return fitdays.Credentials{}, fitdays.Session{}, errors.New("FITDAYS_EMAIL and FITDAYS_PASSWORD are required")
	}
	region := envOr("FITDAYS_REGION", "eu")
	backend := envOr("FITDAYS_BACKEND", "auto")
	creds := fitdays.Credentials{
		Email:       email,
		Region:      region,
		Backend:     backend,
		PlusAPIBase: os.Getenv("FITDAYS_API_BASE"),
	}
	sess := fitdays.Session{APIBase: os.Getenv("FITDAYS_API_BASE")}
	if backend != "plus" {
		creds.LegacyPasswordDigest = fitdays.LegacyPasswordDigest(password)
	}
	if backend != "legacy" {
		creds.PlusAccessCode, creds.PlusAccessSign = fitdays.PlusPasswordDigests(password)
	}
	if backend != "legacy" && backend != "plus" {
		creds.V2PasswordHash = fitdays.V2PasswordHash(password)
	}
	return creds, sess, nil
}

func envOr(key, fallback string) string {
	if value := os.Getenv(key); value != "" {
		return value
	}
	return fallback
}
