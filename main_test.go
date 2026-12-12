package main

import (
	"bytes"
	"crypto/sha256"
	"io"
	"os"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"
)

func TestEmptyFolder(t *testing.T) {
	err := run(t.TempDir(), "1,2", io.Discard)
	if err == nil || !strings.Contains(err.Error(), "no regular files") {
		t.Fatalf("unexpected error: %v", err)
	}
}

func TestWorkerCounts(t *testing.T) {
	for _, raw := range []string{"", " ", "0", "-1", "1,0", "1,,2", "2,", "a", "1.5", "9999999999999999999999"} {
		if _, err := parseWorkers(raw); err == nil {
			t.Errorf("accepted %q", raw)
		}
	}
	counts, err := parseWorkers(" 4, 1,2,4")
	if err != nil || !slices.Equal(counts, []int{4, 1, 2, 4}) {
		t.Fatalf("counts=%v err=%v", counts, err)
	}
}

func TestStreamingAndReport(t *testing.T) {
	dir := t.TempDir()
	if err := os.Mkdir(filepath.Join(dir, "nested"), 0700); err != nil {
		t.Fatal(err)
	}
	data := bytes.Repeat([]byte("abc"), 100000)
	paths := []string{filepath.Join(dir, "a"), filepath.Join(dir, "nested", "empty")}
	for i, p := range paths {
		if err := os.WriteFile(p, [][]byte{data, nil}[i], 0600); err != nil {
			t.Fatal(err)
		}
	}
	want := []result{{int64(len(data)), sha256.Sum256(data)}, {0, sha256.Sum256(nil)}}
	for _, count := range []int{1, 2} {
		got, _, err := measure(paths, count)
		if err != nil || !slices.Equal(got, want) {
			t.Fatalf("%d workers: %v, %v", count, got, err)
		}
	}
	var out bytes.Buffer
	if err := run(dir, "1,8", &out); err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSpace(out.String()), "\n")
	if len(lines) != 4 {
		t.Fatal(out.String())
	}
	for i, prefix := range []string{"1 1 2 300000", "8 2 2 300000"} {
		fields := strings.Fields(lines[i+2])
		if len(fields) != 6 || strings.Join(fields[:4], " ") != prefix {
			t.Fatal(out.String())
		}
	}
}

func TestReadFailure(t *testing.T) {
	_, _, err := measure([]string{filepath.Join(t.TempDir(), "missing")}, 1)
	if err == nil {
		t.Fatal("expected read failure")
	}
}

func TestShuffledMedian(t *testing.T) {
	runOnce := func() []int {
		var order []int
		var report bytes.Buffer
		seen := map[int]int{}
		durations := []time.Duration{90, 1, 3, 2, 4}
		sample := func(_ []string, n int) ([]result, time.Duration, error) {
			order = append(order, n)
			elapsed := durations[seen[n]] * time.Second * time.Duration(n)
			seen[n]++
			return []result{{size: 12 << 20}, {}, {}, {}}, elapsed, nil
		}
		err := benchmark(make([]string, 4), []int{1, 2, 4}, &report, sample)
		if err != nil {
			t.Fatal(err)
		}
		if len(order) != 15 {
			t.Fatal(order)
		}
		varied := false
		for i := 0; i < 15; i += 3 {
			group := slices.Clone(order[i : i+3])
			if !slices.Equal(group, order[:3]) {
				varied = true
			}
			slices.Sort(group)
			if !slices.Equal(group, []int{1, 2, 4}) {
				t.Fatal(order)
			}
		}
		if !varied {
			t.Fatal("identical order every round")
		}
		rows := strings.Split(strings.TrimSpace(report.String()), "\n")
		if len(rows) != 5 {
			t.Fatal(report.String())
		}
		for i, want := range []string{"1 1 4 12582912 3s 4.00", "2 2 4 12582912 6s 2.00", "4 4 4 12582912 12s 1.00"} {
			if strings.Join(strings.Fields(rows[i+2]), " ") != want {
				t.Fatal(report.String())
			}
		}
		return order
	}
	if !slices.Equal(runOnce(), runOnce()) {
		t.Fatal("inconsistent schedule")
	}
}

func TestChangedChecksum(t *testing.T) {
	calls := 0
	err := benchmark([]string{"dummy"}, []int{1}, io.Discard, func([]string, int) ([]result, time.Duration, error) {
		calls++
		var r result
		if calls == 5 {
			r.sum[0] = 1
		}
		return []result{r}, time.Second, nil
	})
	if err == nil || !strings.Contains(err.Error(), "contents changed") {
		t.Fatalf("unexpected error: %v", err)
	}
}
