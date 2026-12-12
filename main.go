// Command batchbench times local file reads and SHA-256 hashing.
package main

import (
	"crypto/sha256"
	"flag"
	"fmt"
	"io"
	"io/fs"
	"math/rand"
	"os"
	"path/filepath"
	"slices"
	"strconv"
	"strings"
	"sync"
	"text/tabwriter"
	"time"
)

func main() {
	workers := flag.String("workers", "1,2,4,8", "comma-separated positive worker counts")
	flag.Usage = func() {
		fmt.Fprintln(os.Stderr, "Usage: batchbench [-workers 1,2,4,8] FOLDER")
		flag.PrintDefaults()
	}
	flag.Parse()
	if flag.NArg() != 1 {
		flag.Usage()
		os.Exit(2)
	}
	if err := run(flag.Arg(0), *workers, os.Stdout); err != nil {
		fmt.Fprintln(os.Stderr, "batchbench:", err)
		os.Exit(1)
	}
}

func parseWorkers(raw string) ([]int, error) {
	var counts []int
	for _, part := range strings.Split(raw, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 {
			return nil, fmt.Errorf("invalid worker count %q (expected a positive integer)", part)
		}
		counts = append(counts, n)
	}
	return counts, nil
}

func filesIn(dir string) ([]string, error) {
	info, err := os.Lstat(dir)
	if err != nil {
		return nil, err
	}
	if !info.IsDir() {
		return nil, fmt.Errorf("%q must be a directory", dir)
	}
	var paths []string
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err
		}
		if d.Type().IsRegular() {
			paths = append(paths, path)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if len(paths) == 0 {
		return nil, fmt.Errorf("no regular files in %q", dir)
	}
	return paths, nil
}

type result struct {
	size int64
	sum  [sha256.Size]byte
}

func hashFile(path string, buf []byte) (result, error) {
	f, err := os.Open(path)
	if err != nil {
		return result{}, err
	}
	defer f.Close()
	h := sha256.New()
	// Hide File.WriteTo so io.CopyBuffer reuses the worker's buffer.
	n, err := io.CopyBuffer(h, struct{ io.Reader }{f}, buf)
	if err != nil {
		return result{}, err
	}
	r := result{size: n}
	h.Sum(r.sum[:0])
	return r, nil
}

func measure(paths []string, workers int) ([]result, time.Duration, error) {
	start := time.Now()
	results := make([]result, len(paths))
	jobs := make(chan int)
	var wg sync.WaitGroup
	var once sync.Once
	var firstErr error
	for range workers {
		wg.Add(1)
		go func() {
			defer wg.Done()
			buf := make([]byte, 128*1024)
			for i := range jobs {
				// Each index has a single writer, independent of completion order.
				r, err := hashFile(paths[i], buf)
				if err != nil {
					once.Do(func() { firstErr = err })
					continue
				}
				results[i] = r
			}
		}()
	}
	for i := range paths {
		jobs <- i
	}
	close(jobs)
	wg.Wait()
	return results, time.Since(start), firstErr
}

func run(dir, raw string, out io.Writer) error {
	counts, err := parseWorkers(raw)
	if err != nil {
		return err
	}
	paths, err := filesIn(dir)
	if err != nil {
		return err
	}
	return benchmark(paths, counts, out, measure)
}

const rounds = 5
const seed = 42

// Shuffle setting indices so the report stays in the requested order.
func benchmark(paths []string, counts []int, out io.Writer, sample func([]string, int) ([]result, time.Duration, error)) error {
	rng := rand.New(rand.NewSource(seed))
	times := make([][rounds]time.Duration, len(counts))
	var baseline []result
	for round := range rounds {
		for _, i := range rng.Perm(len(counts)) {
			results, elapsed, err := sample(paths, min(counts[i], len(paths)))
			if err != nil {
				return fmt.Errorf("round %d, %d workers: %w", round+1, counts[i], err)
			}
			if elapsed <= 0 {
				return fmt.Errorf("timer resolution too low, try a larger batch")
			}
			if baseline == nil {
				baseline = results
			}
			if !slices.Equal(results, baseline) {
				return fmt.Errorf("file contents changed in round %d at %d workers", round+1, counts[i])
			}
			times[i][round] = elapsed
		}
	}
	var total int64
	for _, r := range baseline {
		total += r.size
	}
	if _, err := fmt.Fprintf(out, "Local read-and-hash benchmark (SHA-256, %d rounds, seed %d). Not a production prediction.\n", rounds, seed); err != nil {
		return err
	}
	w := tabwriter.NewWriter(out, 0, 0, 2, ' ', tabwriter.AlignRight)
	fmt.Fprintln(w, "WORKERS\tACTIVE\tFILES\tBYTES\tMEDIAN ELAPSED\tMiB/s\t")
	for i, count := range counts {
		samples := times[i][:]
		slices.Sort(samples)
		median := samples[rounds/2]
		speed := float64(total) / (1 << 20) / median.Seconds()
		fmt.Fprintf(w, "%d\t%d\t%d\t%d\t%s\t%.2f\t\n", count, min(count, len(paths)), len(paths), total, median, speed)
	}
	return w.Flush()
}
