package update

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"sync/atomic"
	"time"

	"github.com/wailsapp/wails/v3/pkg/updater"
)

// A release's program downloads in byte ranges, several at a time, each
// over its own connection, into a file under Feed.CacheDir. What arrived is
// kept: a download the student stopped, or one that failed, carries on
// where it was, in this run or the next. The finished file is checked
// against the signed digest and only then streamed to Wails, which checks
// it again as it stages it.

var (
	// chunkSize is what one request asks for: small enough that the ranges
	// sent over a slower route early on hold up little; tests shrink it.
	chunkSize int64 = 1 << 20
	// parallel is how many ranges download at once. One connection from
	// China to the mirrors carries a few hundred kilobytes a second; eight
	// carry several times as much.
	parallel = 8
	// retryWait is the pause before a range is asked for again, doubled
	// after each failure up to retryWaitMax.
	retryWait    = 500 * time.Millisecond
	retryWaitMax = 4 * time.Second
	// progressEvery is how often a download reports its progress.
	progressEvery = 200 * time.Millisecond
)

// unhealthyAfter failures in a row take a route out of the rotation for
// new ranges, as long as another one still works.
const unhealthyAfter = 3

// ErrDigest means the downloaded program is not the one the signed
// manifest names; what was downloaded is thrown away.
var ErrDigest = errors.New("update: the download does not match the release's digest")

// errNoRanges: the mirror sends the whole program when asked for a part.
var errNoRanges = errors.New("the mirror does not send byte ranges")

// Download implements updater.Provider: it downloads the release's program
// from its mirrors (transfer) and streams it to dst once its digest is
// right. Wails counts what dst receives itself; the student sees the
// download's progress through Feed.Progress.
func (f *Feed) Download(ctx context.Context, rel *updater.Release, dst io.Writer, _ func(written, total int64)) error {
	// Wails installs a release without a digest unchecked, so this never
	// downloads one.
	if rel == nil || rel.Verification == nil || rel.Verification.DigestAlgo != "sha256" || len(rel.Verification.Digest) != sha256.Size {
		return errors.New("update: the release carries no digest")
	}
	urls, _ := rel.Metadata[metaURLs].([]string)
	if len(urls) == 0 || rel.Artifact.Size <= 0 {
		return errors.New("update: the release has no program for this installation")
	}
	t, err := f.open(rel.Verification.Digest, rel.Artifact.Size)
	if err != nil {
		return err
	}
	defer t.close()
	for _, address := range urls {
		t.routes = append(t.routes, f.routes(address)...)
	}
	t.failures = make([]int, len(t.routes))
	t.noRange = make([]bool, len(t.routes))
	t.active = make([]int, len(t.routes))
	t.speed = make([]float64, len(t.routes))
	if err := t.run(ctx); err != nil {
		return err
	}
	return t.deliver(dst)
}

// transfer is one release's program on its way: the file it fills, which
// of its ranges are in, and the routes to its mirrors.
type transfer struct {
	feed   *Feed
	digest []byte
	size   int64
	chunk  int64
	file   *os.File
	// part is the program so far and record the ranges it holds; temp is
	// a folder that goes with the transfer when there is no CacheDir.
	part, record, temp string
	routes             []route

	mu   sync.Mutex
	done []bool
	// Per route: failures in a row, whether it sends the whole program for
	// a range, the ranges under way, and how fast its ranges came, in bytes
	// a second (0 before the first).
	failures []int
	noRange  []bool
	active   []int
	speed    []float64
	err      error // the first range that could not be had
	closed   bool

	// got is what the file holds of the program, ranges under way included.
	got atomic.Int64
}

// downloadRecord is the record beside a part file: the ranges it holds.
type downloadRecord struct {
	Size  int64 `json:"size"`
	Chunk int64 `json:"chunk"`
	Done  []int `json:"done"`
}

// open takes up the transfer of the program with digest, continuing what an
// earlier attempt left in CacheDir; whatever is there for another release
// goes.
func (f *Feed) open(digest []byte, size int64) (*transfer, error) {
	dir, temp := f.CacheDir, ""
	if dir == "" {
		var err error
		if dir, err = os.MkdirTemp("", "tougemom-update-*"); err != nil {
			return nil, err
		}
		temp = dir
	} else if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, err
	}
	name := hex.EncodeToString(digest)
	sweepDownloads(dir, name)
	t := &transfer{
		feed: f, digest: digest, size: size, chunk: chunkSize, temp: temp,
		part: filepath.Join(dir, name+".part"), record: filepath.Join(dir, name+".json"),
	}
	t.done = make([]bool, int((size+t.chunk-1)/t.chunk))
	file, err := os.OpenFile(t.part, os.O_RDWR|os.O_CREATE, 0o600)
	if err != nil {
		t.removeTemp()
		return nil, err
	}
	t.file = file
	if info, err := file.Stat(); err == nil && info.Size() == size {
		t.readRecord()
	} else if err := file.Truncate(size); err != nil {
		t.close()
		return nil, err
	}
	for i, in := range t.done {
		if in {
			t.got.Add(t.length(i))
		}
	}
	return t, nil
}

// sweepDownloads removes the files of other releases' downloads from dir.
func sweepDownloads(dir, keep string) {
	entries, _ := os.ReadDir(dir)
	for _, entry := range entries {
		name := entry.Name()
		if entry.IsDir() || strings.HasPrefix(name, keep+".") {
			continue
		}
		if strings.HasSuffix(name, ".part") || strings.HasSuffix(name, ".json") || strings.HasSuffix(name, ".tmp") {
			_ = os.Remove(filepath.Join(dir, name))
		}
	}
}

func (t *transfer) readRecord() {
	data, err := os.ReadFile(t.record)
	if err != nil {
		return
	}
	var r downloadRecord
	if json.Unmarshal(data, &r) != nil || r.Size != t.size || r.Chunk != t.chunk {
		return
	}
	for _, i := range r.Done {
		if i >= 0 && i < len(t.done) {
			t.done[i] = true
		}
	}
}

// saveRecord writes down the ranges the file holds; t.mu is held.
func (t *transfer) saveRecord() {
	r := downloadRecord{Size: t.size, Chunk: t.chunk}
	for i, in := range t.done {
		if in {
			r.Done = append(r.Done, i)
		}
	}
	data, _ := json.Marshal(r)
	if os.WriteFile(t.record+".tmp", data, 0o600) == nil {
		_ = os.Rename(t.record+".tmp", t.record)
	}
}

// length is the size of range i; the last one is shorter.
func (t *transfer) length(i int) int64 {
	return min(t.chunk, t.size-int64(i)*t.chunk)
}

func (t *transfer) close() {
	t.mu.Lock()
	closed := t.closed
	t.closed = true
	t.mu.Unlock()
	if !closed {
		_ = t.file.Close()
	}
	t.removeTemp()
}

func (t *transfer) removeTemp() {
	if t.temp != "" {
		_ = os.RemoveAll(t.temp)
	}
}

// discard throws away the file and its record.
func (t *transfer) discard() {
	t.close()
	_ = os.Remove(t.part)
	_ = os.Remove(t.record)
}

// run downloads the ranges the file lacks, from mirrors that send ranges,
// or the whole program in one piece from one that does not.
func (t *transfer) run(ctx context.Context) error {
	var missing []int
	for i, in := range t.done {
		if !in {
			missing = append(missing, i)
		}
	}
	if len(missing) == 0 {
		return nil
	}
	stop := t.report(ctx)
	err := t.ranges(ctx, missing)
	if errors.Is(err, errNoRanges) && ctx.Err() == nil {
		err = t.whole(ctx)
	}
	stop()
	return err
}

// ranges has parallel workers download the missing ranges; the first range
// that cannot be had stops them all.
func (t *transfer) ranges(ctx context.Context, missing []int) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	work := make(chan int)
	var wg sync.WaitGroup
	for range min(parallel, len(missing)) {
		wg.Add(1)
		go func() {
			defer wg.Done()
			for i := range work {
				if err := t.fetchRange(ctx, i); err != nil {
					t.mu.Lock()
					if t.err == nil && ctx.Err() == nil {
						t.err = err
					}
					t.mu.Unlock()
					cancel()
					return
				}
			}
		}()
	}
feed:
	for _, i := range missing {
		select {
		case work <- i:
		case <-ctx.Done():
			break feed
		}
	}
	close(work)
	wg.Wait()
	t.mu.Lock()
	err := t.err
	t.mu.Unlock()
	if err != nil {
		return err
	}
	return ctx.Err()
}

// fetchRange downloads range i, trying it again over the next route after
// a failure, and the routes over again, with a growing pause.
func (t *transfer) fetchRange(ctx context.Context, i int) error {
	var failures []error
	wait := retryWait
	for attempt := range 2*len(t.routes) + 2 {
		r, ok := t.pick(attempt)
		if !ok {
			return errNoRanges
		}
		err := t.fetch(ctx, r, i)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		failures = append(failures, fmt.Errorf("%s: %w", t.routes[r].name, err))
		t.mu.Lock()
		t.failures[r]++
		if errors.Is(err, errNoRanges) {
			t.noRange[r] = true
		}
		t.mu.Unlock()
		select {
		case <-time.After(wait):
		case <-ctx.Done():
			return ctx.Err()
		}
		wait = min(2*wait, retryWaitMax)
	}
	off := int64(i) * t.chunk
	return fmt.Errorf("bytes %d-%d: %w", off, off+t.length(i)-1, errors.Join(failures...))
}

// pick is the route for a range's attempt. A range's first try goes to the
// first mirror that works, over its fastest route: the routes there, through
// the system's proxy and directly, share the ranges until each has brought
// one, and then the one whose ranges came fastest takes the rest. A range
// that failed tries the routes that work in turn.
func (t *transfer) pick(attempt int) (int, bool) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var working, usable []int
	for r := range t.routes {
		if t.noRange[r] {
			continue
		}
		usable = append(usable, r)
		if t.failures[r] < unhealthyAfter {
			working = append(working, r)
		}
	}
	if len(usable) == 0 {
		return 0, false
	}
	if len(working) == 0 {
		working = usable
	}
	if attempt > 0 {
		return working[attempt%len(working)], true
	}
	var tier []int
	unmeasured := false
	for _, r := range working {
		if t.routes[r].url == t.routes[working[0]].url {
			tier = append(tier, r)
			unmeasured = unmeasured || t.speed[r] == 0
		}
	}
	// While measuring, the route with the fewest ranges under way, one not
	// yet measured before another.
	load := func(r int) int {
		if t.speed[r] == 0 {
			return 2 * t.active[r]
		}
		return 2*t.active[r] + 1
	}
	best := tier[0]
	for _, r := range tier[1:] {
		if (unmeasured && load(r) < load(best)) || (!unmeasured && t.speed[r] > t.speed[best]) {
			best = r
		}
	}
	return best, true
}

// fetch downloads range i over route r into its place in the file.
func (t *transfer) fetch(ctx context.Context, r, i int) error {
	off, n := int64(i)*t.chunk, t.length(i)
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.routes[r].url, nil)
	if err != nil {
		return err
	}
	req.Header.Set("Range", fmt.Sprintf("bytes=%d-%d", off, off+n-1))
	t.mu.Lock()
	t.active[r]++
	t.mu.Unlock()
	defer func() {
		t.mu.Lock()
		t.active[r]--
		t.mu.Unlock()
	}()
	start := time.Now()
	resp, err := t.routes[r].client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	switch {
	case resp.StatusCode == http.StatusPartialContent:
		if err := checkRange(resp.Header.Get("Content-Range"), off, n, t.size); err != nil {
			return err
		}
	case resp.StatusCode == http.StatusOK && n == t.size:
		// The whole program was asked for and comes whole.
	case resp.StatusCode == http.StatusOK:
		return errNoRanges
	default:
		return statusError(resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != n {
		return fmt.Errorf("the mirror sends %d bytes for %d", resp.ContentLength, n)
	}
	if got, err := t.copyAt(ctx, cancel, resp.Body, off, n); err != nil {
		t.got.Add(-got)
		return err
	}
	rate := float64(n) / max(time.Since(start).Seconds(), 1e-6)
	t.mu.Lock()
	defer t.mu.Unlock()
	t.done[i] = true
	t.failures[r] = 0
	if t.speed[r] == 0 {
		t.speed[r] = rate
	} else {
		t.speed[r] = (t.speed[r] + rate) / 2
	}
	t.saveRecord()
	return nil
}

// checkRange accepts a Content-Range of exactly the n bytes at off of a
// program of size bytes.
func checkRange(header string, off, n, size int64) error {
	spec, ok := strings.CutPrefix(header, "bytes ")
	span, total, ok2 := strings.Cut(spec, "/")
	first, last, ok3 := strings.Cut(span, "-")
	a, errA := strconv.ParseInt(first, 10, 64)
	b, errB := strconv.ParseInt(last, 10, 64)
	if !ok || !ok2 || !ok3 || errA != nil || errB != nil || a != off || b != off+n-1 || (total != "*" && total != strconv.FormatInt(size, 10)) {
		return fmt.Errorf("the mirror sends %q for bytes %d-%d of %d", header, off, off+n-1, size)
	}
	return nil
}

// copyAt writes body, which must be n bytes, at off in the file. It gives up
// when nothing arrives for stallTimeout, and returns how much it wrote.
func (t *transfer) copyAt(ctx context.Context, cancel context.CancelFunc, body io.Reader, off, n int64) (int64, error) {
	stalled := time.AfterFunc(stallTimeout, cancel)
	defer stalled.Stop()
	buf := make([]byte, 64<<10)
	var written int64
	for {
		k, readErr := body.Read(buf)
		if k > 0 {
			stalled.Reset(stallTimeout)
			if written+int64(k) > n {
				return written, errors.New("the mirror sends more than was asked for")
			}
			if _, err := t.file.WriteAt(buf[:k], off+written); err != nil {
				return written, err
			}
			written += int64(k)
			t.got.Add(int64(k))
		}
		if readErr == io.EOF {
			if written != n {
				return written, fmt.Errorf("the download ended after %d of %d bytes", written, n)
			}
			return written, nil
		}
		if readErr != nil {
			if ctx.Err() != nil {
				readErr = fmt.Errorf("no data for %s: %w", stallTimeout, readErr)
			}
			return written, readErr
		}
	}
}

// whole downloads the program in one piece, for mirrors that do not send
// ranges, from the first route that sends it.
func (t *transfer) whole(ctx context.Context) error {
	t.mu.Lock()
	clear(t.done)
	t.mu.Unlock()
	t.got.Store(0)
	var failures []error
	for r := range t.routes {
		err := t.fetchWhole(ctx, r)
		if err == nil {
			return nil
		}
		if ctx.Err() != nil {
			return ctx.Err()
		}
		failures = append(failures, fmt.Errorf("%s: %w", t.routes[r].name, err))
	}
	return errors.Join(failures...)
}

func (t *transfer) fetchWhole(ctx context.Context, r int) error {
	ctx, cancel := context.WithCancel(ctx)
	defer cancel()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, t.routes[r].url, nil)
	if err != nil {
		return err
	}
	resp, err := t.routes[r].client.Do(req)
	if err != nil {
		return err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return statusError(resp.StatusCode)
	}
	if resp.ContentLength >= 0 && resp.ContentLength != t.size {
		return fmt.Errorf("the mirror sends %d bytes, the release has %d", resp.ContentLength, t.size)
	}
	if got, err := t.copyAt(ctx, cancel, resp.Body, 0, t.size); err != nil {
		t.got.Add(-got)
		return err
	}
	t.mu.Lock()
	defer t.mu.Unlock()
	for i := range t.done {
		t.done[i] = true
	}
	t.saveRecord()
	return nil
}

// report passes the progress to Feed.Progress until the returned stop,
// which reports it once more.
func (t *transfer) report(ctx context.Context) (stop func()) {
	progress := t.feed.Progress
	if progress == nil {
		return func() {}
	}
	quit, finished := make(chan struct{}), make(chan struct{})
	go func() {
		defer close(finished)
		tick := time.NewTicker(progressEvery)
		defer tick.Stop()
		for {
			progress(max(0, t.got.Load()), t.size)
			select {
			case <-tick.C:
			case <-quit:
				return
			case <-ctx.Done():
				return
			}
		}
	}()
	return func() {
		close(quit)
		<-finished
		progress(min(max(0, t.got.Load()), t.size), t.size)
	}
}

// deliver streams the finished file to dst if its digest is right; either
// way the file goes.
func (t *transfer) deliver(dst io.Writer) error {
	if _, err := t.file.Seek(0, io.SeekStart); err != nil {
		return err
	}
	sum := sha256.New()
	n, err := io.Copy(io.MultiWriter(sum, dst), io.LimitReader(t.file, t.size))
	if err != nil {
		return err
	}
	t.discard()
	if n != t.size || !bytes.Equal(sum.Sum(nil), t.digest) {
		return ErrDigest
	}
	return nil
}
