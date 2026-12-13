package main

import (
	"bufio"
	"context"
	"fmt"
	"io"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"
)

// series is one scrape of the server's /metrics: the full series name (with labels) → value.
type series map[string]float64

// parseMetrics reads the Prometheus text format: comment lines are skipped, each other line is `name{labels} value`.
func parseMetrics(r io.Reader) (series, error) {
	out := series{}
	sc := bufio.NewScanner(r)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		i := strings.LastIndexByte(line, ' ')
		if i < 0 {
			return nil, fmt.Errorf("metrics: line without a value: %q", line)
		}
		v, err := strconv.ParseFloat(line[i+1:], 64)
		if err != nil {
			return nil, fmt.Errorf("metrics: bad value in %q: %w", line, err)
		}
		out[line[:i]] = v
	}
	return out, sc.Err()
}

// sum adds every series of one metric name (all its label values).
func (s series) sum(name string) float64 {
	var t float64
	for k, v := range s {
		if k == name || strings.HasPrefix(k, name+"{") {
			t += v
		}
	}
	return t
}

// with returns the series of one metric name, keyed by the full series name.
func (s series) with(name string) series {
	out := series{}
	for k, v := range s {
		if k == name || strings.HasPrefix(k, name+"{") {
			out[k] = v
		}
	}
	return out
}

// scraper polls /metrics and keeps the first scrape, the latest and the peak of each series.
type scraper struct {
	url    string
	client *http.Client

	mu                   sync.Mutex
	first, last, peak    series
	failures, successful int
}

func newScraper(url string) *scraper {
	return &scraper{url: url, client: &http.Client{Timeout: 5 * time.Second}}
}

func (s *scraper) scrape(ctx context.Context) (series, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, s.url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := s.client.Do(req)
	if err != nil {
		s.note(nil)
		return nil, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		s.note(nil)
		return nil, fmt.Errorf("metrics: %s", resp.Status)
	}
	m, err := parseMetrics(resp.Body)
	if err != nil {
		s.note(nil)
		return nil, err
	}
	s.note(m)
	return m, nil
}

func (s *scraper) note(m series) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if m == nil {
		s.failures++
		return
	}
	s.successful++
	if s.first == nil {
		s.first = m
	}
	s.last = m
	if s.peak == nil {
		s.peak = series{}
	}
	for k, v := range m {
		if p, ok := s.peak[k]; !ok || v > p {
			s.peak[k] = v
		}
	}
}

// poll scrapes every interval until ctx ends.
func (s *scraper) poll(ctx context.Context, every time.Duration) {
	t := time.NewTicker(every)
	defer t.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-t.C:
			_, _ = s.scrape(ctx)
		}
	}
}

func (s *scraper) results() (first, last, peak series, failures int) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.first, s.last, s.peak, s.failures
}
