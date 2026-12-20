package main

import (
    "context"
    "errors"
    "flag"
    "fmt"
    "math"
    "os"
    "time"
)

type prediction struct {
    Workers int `json:"workers"`
    Samples int `json:"training_samples"`
    MeanWallSeconds float64 `json:"predicted_wall_seconds"`
    MeanCPUSeconds float64 `json:"predicted_worker_cpu_seconds"`
}

type evaluation struct {
    Role string `json:"role"`
    Trial trial `json:"trial"`
}

type summary struct {
    BaselineMeanWallSeconds float64 `json:"baseline_mean_wall_seconds"`
    SelectedMeanWallSeconds float64 `json:"selected_mean_wall_seconds"`
    BaselineMeanWorkerCPUSeconds float64 `json:"baseline_mean_worker_cpu_seconds"`
    SelectedMeanWorkerCPUSeconds float64 `json:"selected_mean_worker_cpu_seconds"`
    CPUSecondsReductionPercent float64 `json:"worker_cpu_seconds_reduction_percent"`
    AllowedSlowdownMet bool `json:"heldout_latency_constraint_met"`
    DifferentConfiguration bool `json:"different_configuration"`
}

type benchmarkReport struct {
    Method string `json:"method"`
    Limitation string `json:"limitation"`
    BaselineWorkers int `json:"baseline_workers"`
    SelectedWorkers int `json:"selected_workers"`
    MaxSlowdown float64 `json:"max_slowdown_factor"`
    Training []trial `json:"training_trials"`
    Predictions []prediction `json:"learned_predictions"`
    Evaluation []evaluation `json:"heldout_evaluation"`
    Summary summary `json:"summary"`
}

func learn(training []trial, slowdown float64) ([]prediction, int, error) {
    if math.IsNaN(slowdown) || math.IsInf(slowdown, 0) || slowdown < 1 || slowdown > 2 {
        return nil, 0, errors.New("latency factor must be 1–2")
    }
    models := make([]prediction, 3)
    for i := range models { models[i].Workers = i+1 }
    for _, t := range training {
        if t.Workers < 1 || t.Workers > 3 || t.WallSeconds <= 0 || t.WorkerCPUSeconds <= 0 {
            return nil, 0, errors.New("invalid training sample")
        }
        m := &models[t.Workers-1]
        m.Samples++
        m.MeanWallSeconds += t.WallSeconds
        m.MeanCPUSeconds += t.WorkerCPUSeconds
    }
    for i := range models {
        m := &models[i]
        if m.Samples == 0 { return nil, 0, errors.New("training missing a candidate") }
        m.MeanWallSeconds /= float64(m.Samples)
        m.MeanCPUSeconds /= float64(m.Samples)
    }
    // Empirical supervised lookup model over the discrete worker-count feature.
    // Default to unchanged configuration when observed gains are below 2%.
    base := models[2]
    best := base
    for _, m := range models[:2] {
        if m.MeanWallSeconds <= base.MeanWallSeconds*slowdown &&
            m.MeanCPUSeconds < base.MeanCPUSeconds*0.98 &&
            m.MeanCPUSeconds < best.MeanCPUSeconds {
            best = m
        }
    }
    return models, best.Workers, nil
}

func summarize(eval []evaluation, slowdown float64, selected int) (summary, error) {
    var s summary
    var a, b int
    for _, e := range eval {
        switch e.Role {
        case "baseline":
            a++
            s.BaselineMeanWallSeconds += e.Trial.WallSeconds
            s.BaselineMeanWorkerCPUSeconds += e.Trial.WorkerCPUSeconds
        case "selected":
            b++
            s.SelectedMeanWallSeconds += e.Trial.WallSeconds
            s.SelectedMeanWorkerCPUSeconds += e.Trial.WorkerCPUSeconds
        default:
            return s, errors.New("invalid evaluation role")
        }
    }
    if a == 0 || a != b { return s, errors.New("unbalanced evaluation") }
    s.BaselineMeanWallSeconds /= float64(a)
    s.BaselineMeanWorkerCPUSeconds /= float64(a)
    s.SelectedMeanWallSeconds /= float64(b)
    s.SelectedMeanWorkerCPUSeconds /= float64(b)
    if s.BaselineMeanWorkerCPUSeconds <= 0 || s.BaselineMeanWallSeconds <= 0 {
        return s, errors.New("invalid baseline")
    }
    s.CPUSecondsReductionPercent = 100*(1-s.SelectedMeanWorkerCPUSeconds/s.BaselineMeanWorkerCPUSeconds)
    s.AllowedSlowdownMet = s.SelectedMeanWallSeconds <= slowdown*s.BaselineMeanWallSeconds
    s.DifferentConfiguration = selected != 3
    return s,nil
}

func benchmark(args []string) error {
    fs := flag.NewFlagSet("benchmark", flag.ContinueOnError)
    jobs := fs.Int("jobs", 120, "jobs per trial (1–240)")
    rounds := fs.Int("rounds", 60000, "hash rounds per job")
    train := fs.Int("train", 2, "training repeats per candidate (1–3)")
    eval := fs.Int("eval", 2, "held-out pairs (1–3)")
    slowdown := fs.Float64("slowdown", 1.25, "maximum wall time relative to baseline (1–2)")
    if err := fs.Parse(args); err != nil { return err }
    if !validWork(*jobs,*rounds) || *train<1 || *train>3 || *eval<1 || *eval>3 ||
       math.IsNaN(*slowdown) || *slowdown<1 || *slowdown>2 || fs.NArg()!=0 {
        return errors.New("invalid benchmark bounds")
    }
    ctx,cancel := context.WithTimeout(context.Background(), 5*time.Minute)
    defer cancel()
    report := benchmarkReport{
        Method:"empirical worker-count model; independent repeated runs on identical inputs; CPU-time objective with latency constraint",
        Limitation:"worker process CPU-time is a proxy, not power or electricity; one physical Mac, no water or thermal measurement; no claim if unchanged or held-out result fails",
        BaselineWorkers:3, MaxSlowdown:*slowdown,
    }
    checksum := ""
    next := func(workers int) (trial, error) {
        t, err := runTrial(ctx, workerURLs[:workers], *jobs, *rounds)
        if err != nil { return t, err }
        if checksum == "" { checksum = t.Checksum }
        if t.Checksum != checksum { return t, errors.New("workload outputs differ") }
        fmt.Fprintf(os.Stderr,"Completed %d workers: %.2fs elapsed, %.3fs worker CPU\n",
            workers,t.WallSeconds,t.WorkerCPUSeconds)
        select {
        case <-ctx.Done(): return t,ctx.Err()
        case <-time.After(2*time.Second):
        }
        return t,nil
    }
    // Rotate order across repetitions to reduce warm-up order bias.
    for round:=0;round<*train;round++ {
        for slot:=0;slot<3;slot++ {
            t,err:=next((round+slot+2)%3+1)
            if err!=nil {return err}
            report.Training=append(report.Training,t)
        }
    }
    models,selected,err:=learn(report.Training,*slowdown)
    if err!=nil {return err}
    report.Predictions=models
    report.SelectedWorkers=selected
    // Fresh runs not used during candidate selection, with alternating order.
    for i:=0;i<*eval;i++ {
        roles:=[]string{"baseline","selected"}
        if i%2==1 {roles[0],roles[1]=roles[1],roles[0]}
        for _,role:=range roles {
            w:=3
            if role=="selected" {w=selected}
            t,err:=next(w)
            if err!=nil {return err}
            report.Evaluation=append(report.Evaluation,evaluation{role,t})
        }
    }
    report.Summary,err=summarize(report.Evaluation,*slowdown,selected)
    if err!=nil {return err}
    return printJSON(report)
}
