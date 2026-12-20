package main

import (
    "bytes"
    "context"
    "crypto/sha256"
    "encoding/binary"
    "encoding/hex"
    "encoding/json"
    "errors"
    "flag"
    "fmt"
    "io"
    "log"
    "net/http"
    "os"
    "sync"
    "syscall"
    "time"
)

const (
    maxJobs = 720
    maxRounds = 60000
    runTimeout = 45 * time.Second
)

var workerURLs = []string{
    "http://worker-a:8080",
    "http://worker-b:8080",
    "http://worker-c:8080",
}

type job struct {
    ID int `json:"id"`
    Rounds int `json:"rounds"`
}

type jobResult struct {
    ID int `json:"id"`
    Digest string `json:"digest"`
    CPUSeconds float64 `json:"cpu_seconds"`
}

type trial struct {
    Workers int `json:"workers"`
    Jobs int `json:"jobs"`
    Rounds int `json:"rounds_per_job"`
    Start time.Time `json:"start_utc"`
    End time.Time `json:"end_utc"`
    WallSeconds float64 `json:"wall_seconds"`
    WorkerCPUSeconds float64 `json:"worker_cpu_seconds"`
    Checksum string `json:"checksum"`
}

func validWork(jobs, rounds int) bool {
    return jobs >= 1 && jobs <= maxJobs && rounds >= 1000 && rounds <= maxRounds
}

// A deterministic synthetic integrity-check workload. Same jobs => same output,
// independent of worker count and completion order.
func compute(ctx context.Context, j job) (string, error) {
    var block [1024]byte
    binary.LittleEndian.PutUint64(block[:8], uint64(j.ID))
    for i := 0; i < j.Rounds; i++ {
        if i%256 == 0 {
            select {
            case <-ctx.Done():
                return "", ctx.Err()
            default:
            }
        }
        digest := sha256.Sum256(block[:])
        copy(block[:32], digest[:])
    }
    return hex.EncodeToString(block[:32]), nil
}

func processCPU() (float64, error) {
    var r syscall.Rusage
    if err := syscall.Getrusage(syscall.RUSAGE_SELF, &r); err != nil {
        return 0, err
    }
    return float64(r.Utime.Sec+r.Stime.Sec) +
        float64(r.Utime.Usec+r.Stime.Usec)/1e6, nil
}

func workerHandler() http.Handler {
    mux := http.NewServeMux()
    slot := make(chan struct{}, 1)
    mux.HandleFunc("/health", func(w http.ResponseWriter, r *http.Request) {
        w.WriteHeader(http.StatusOK)
    })
    mux.HandleFunc("/job", func(w http.ResponseWriter, r *http.Request) {
        if r.Method != http.MethodPost {
            http.Error(w, "POST required", http.StatusMethodNotAllowed)
            return
        }
        var j job
        if err := json.NewDecoder(http.MaxBytesReader(w, r.Body, 1024)).Decode(&j); err != nil ||
            j.ID < 0 || j.ID >= maxJobs || !validWork(1, j.Rounds) {
            http.Error(w, "invalid bounded job", http.StatusBadRequest)
            return
        }
        select {
        case slot <- struct{}{}:
            defer func(){ <-slot }()
        default:
            http.Error(w, "worker busy", http.StatusTooManyRequests)
            return
        }
        ctx, cancel := context.WithTimeout(r.Context(), 15*time.Second)
        defer cancel()
        before, err := processCPU()
        if err != nil {
            http.Error(w, "CPU accounting unavailable", 500)
            return
        }
        digest, err := compute(ctx, j)
        if err != nil {
            http.Error(w, "job cancelled", http.StatusRequestTimeout)
            return
        }
        after, err := processCPU()
        if err != nil || after < before {
            http.Error(w, "CPU accounting unavailable", 500)
            return
        }
        w.Header().Set("Content-Type", "application/json")
        _ = json.NewEncoder(w).Encode(jobResult{j.ID, digest, after-before})
    })
    mux.HandleFunc("/batch", batchHandler(slot))
    return mux
}

func callWorker(ctx context.Context, client *http.Client, url string, j job) (jobResult, error) {
    var result jobResult
    data, err := json.Marshal(j)
    if err != nil { return result, err }
    req, err := http.NewRequestWithContext(ctx, http.MethodPost, url+"/job", bytes.NewReader(data))
    if err != nil { return result, err }
    req.Header.Set("Content-Type", "application/json")
    resp, err := client.Do(req)
    if err != nil { return result, err }
    defer resp.Body.Close()
    if resp.StatusCode != 200 {
        message, _ := io.ReadAll(io.LimitReader(resp.Body, 1024))
        return result, fmt.Errorf("worker returned %s: %s", resp.Status, message)
    }
    if err := json.NewDecoder(io.LimitReader(resp.Body, 2048)).Decode(&result); err != nil {
        return result, err
    }
    digest, err := hex.DecodeString(result.Digest)
    if err != nil || len(digest) != 32 || result.ID != j.ID || result.CPUSeconds < 0 {
        return result, errors.New("invalid result")
    }
    return result, nil
}

func runTrial(parent context.Context, urls []string, jobs, rounds int) (trial, error) {
    t := trial{Workers:len(urls), Jobs:jobs, Rounds:rounds}
    if !validWork(jobs, rounds) || len(urls) < 1 || len(urls) > 3 {
        return t, errors.New("invalid lab bounds")
    }
    ctx, cancel := context.WithTimeout(parent, runTimeout)
    defer cancel()
    queue := make(chan job, jobs)
    for i := 0; i < jobs; i++ { queue <- job{i, rounds} }
    close(queue)
    results := make([]jobResult, jobs)
    errCh := make(chan error, len(urls))
    transport := &http.Transport{MaxIdleConns:3, MaxIdleConnsPerHost:1, IdleConnTimeout:10*time.Second}
    defer transport.CloseIdleConnections()
    client := &http.Client{
        Transport:transport,
        Timeout:20*time.Second,
        CheckRedirect:func(_ *http.Request, _ []*http.Request) error {return http.ErrUseLastResponse},
    }
    var wg sync.WaitGroup
    t.Start = time.Now().UTC()
    for _, url := range urls {
        wg.Add(1)
        go func(url string) {
            defer wg.Done()
            for j := range queue {
                if ctx.Err() != nil { return }
                result, err := callWorker(ctx, client, url, j)
                if err != nil {
                    errCh <- err
                    cancel()
                    return
                }
                results[j.ID] = result
            }
        }(url)
    }
    wg.Wait()
    t.End = time.Now().UTC()
    t.WallSeconds = t.End.Sub(t.Start).Seconds()
    close(errCh)
    for err := range errCh { return t, err }
    if err := ctx.Err(); err != nil { return t, err }
    sum := sha256.New()
    for i, result := range results {
        if result.ID != i || len(result.Digest) != 64 {
            return t, errors.New("missing job result")
        }
        _, _ = io.WriteString(sum, result.Digest)
        t.WorkerCPUSeconds += result.CPUSeconds
    }
    t.Checksum = hex.EncodeToString(sum.Sum(nil))
    return t, nil
}

func printJSON(v any) error {
    enc := json.NewEncoder(os.Stdout)
    enc.SetIndent("", "  ")
    return enc.Encode(v)
}

func main() {
    if err := execute(os.Args[1:]); err != nil {
        log.Print(err)
        os.Exit(1)
    }
}

func execute(args []string) error {
    if len(args) == 0 {
        return errors.New("commands: worker, health, run, benchmark, power, schedule-calibrate, schedule-learn, schedule-eval, schedule-report, v3-calibrate, v3-learn, v3-eval, v3-report")
    }
    switch args[0] {
    case "worker":
        srv := &http.Server{Addr:":8080", Handler:workerHandler(), ReadHeaderTimeout:3*time.Second,
            ReadTimeout:5*time.Second, WriteTimeout:20*time.Second, IdleTimeout:15*time.Second}
        return srv.ListenAndServe()
    case "health":
        c := &http.Client{Timeout:time.Second}
        r, err := c.Get("http://127.0.0.1:8080/health")
        if err != nil { return err }
        r.Body.Close()
        if r.StatusCode != 200 { return errors.New("unhealthy") }
        return nil
    case "run":
        fs := flag.NewFlagSet("run", flag.ContinueOnError)
        jobs := fs.Int("jobs", 120, "number of identical jobs (1–720)")
        rounds := fs.Int("rounds", 60000, "hash rounds per job (1000–60000)")
        workers := fs.Int("workers", 3, "number of active lab workers (1–3)")
        if err := fs.Parse(args[1:]); err != nil { return err }
        if *workers < 1 || *workers > 3 || fs.NArg() != 0 { return errors.New("invalid workers or arguments") }
        t, err := runTrial(context.Background(), workerURLs[:*workers], *jobs, *rounds)
        if err != nil { return err }
        return printJSON(t)
    case "benchmark":
        return benchmark(args[1:])
    case "power":
        return powerCommand(args[1:])
    case "schedule-calibrate":
        return scheduleCalibrate(args[1:])
    case "schedule-learn":
        return scheduleLearn(args[1:])
    case "schedule-eval":
        return scheduleEval(args[1:])
    case "schedule-report":
        return scheduleReport(args[1:])
    case "v3-calibrate":
        return v3Calibrate(args[1:])
    case "v3-learn":
        return v3Learn(args[1:])
    case "v3-eval":
        return v3Eval(args[1:])
    case "v3-report":
        return v3Report(args[1:])
    default:
        return fmt.Errorf("unknown command %q", args[0])
    }
}
