package main

import (
    "context"
    "math"
    "net/http/httptest"
    "strings"
    "testing"
    "time"
)

func TestSameWorkOneAndThreeWorkers(t *testing.T) {
    var urls []string
    for i:=0;i<3;i++ {
        s:=httptest.NewServer(workerHandler())
        defer s.Close()
        urls=append(urls,s.URL)
    }
    a,err:=runTrial(context.Background(),urls[:1],12,1000)
    if err!=nil {t.Fatal(err)}
    b,err:=runTrial(context.Background(),urls,12,1000)
    if err!=nil {t.Fatal(err)}
    if a.Checksum!=b.Checksum || a.Jobs!=b.Jobs || a.Workers!=1 || b.Workers!=3 {
        t.Fatalf("different work: %+v %+v",a,b)
    }
}

func TestLearnConstrainedChoice(t *testing.T) {
    ts:=[]trial{
        {Workers:1,WallSeconds:8,WorkerCPUSeconds:1},
        {Workers:2,WallSeconds:4.9,WorkerCPUSeconds:2},
        {Workers:3,WallSeconds:4,WorkerCPUSeconds:3},
    }
    _,choice,err:=learn(ts,1.25)
    if err!=nil || choice!=2 {t.Fatalf("choice %d, %v",choice,err)}
    ts[1].WorkerCPUSeconds=2.99
    _,choice,err=learn(ts,1.25)
    if err!=nil || choice!=3 {t.Fatalf("noise must keep baseline: %d %v",choice,err)}
}

func TestInvalidBoundsAndTimeout(t *testing.T) {
    if validWork(maxJobs+1,1000) || validWork(1,60001) || validWork(0,1000) {
        t.Fatal("bounds not enforced")
    }
    ctx,cancel:=context.WithCancel(context.Background())
    cancel()
    if _,err:=compute(ctx,job{0,1000});err==nil {t.Fatal("cancel ignored")}
}

func TestPowerIntegration(t *testing.T) {
    input:=`*** Sampled system activity (Fri Dec 18 12:00:01 2026 +0000) (1000.0ms elapsed) ***
CPU Power: 2000 mW
GPU Power: 400 mW
*** Sampled system activity (Fri Dec 18 12:00:02 2026 +0000) (1000.0ms elapsed) ***
CPU Power: 2000 mW
*** Sampled system activity (Fri Dec 18 12:00:03 2026 +0000) (1000.0ms elapsed) ***
CPU Power: 2000 mW
*** Sampled system activity (Fri Dec 18 12:00:04 2026 +0000) (1000.0ms elapsed) ***
CPU Power: 2000 mW
*** Sampled system activity (Fri Dec 18 12:00:05 2026 +0000) (1000.0ms elapsed) ***
CPU Power: 2000 mW
`
    samples,err:=parsePower(strings.NewReader(input),time.UTC)
    if err!=nil {t.Fatal(err)}
    start:=time.Date(2026,12,18,12,0,0,0,time.UTC)
    e:=evaluation{"baseline",trial{Workers:3,Jobs:12,Start:start,End:start.Add(5*time.Second)}}
    p:=estimate(samples,e)
    if !p.Valid || p.EstimatedCPUWh==nil || math.Abs(*p.EstimatedCPUWh-10.0/3600)>1e-9 {
        t.Fatalf("unexpected integration: %+v",p)
    }
    p=estimate(samples[:1],e)
    if p.Valid || p.EstimatedCPUWh!=nil {t.Fatal("unavailable data converted to apparent savings")}
}

func TestHeldoutNegativeReduction(t *testing.T) {
    s,err:=summarize([]evaluation{
        {"baseline",trial{WallSeconds:4,WorkerCPUSeconds:3}},
        {"selected",trial{WallSeconds:6,WorkerCPUSeconds:4}},
    },1.25,2)
    if err!=nil || s.AllowedSlowdownMet || s.CPUSecondsReductionPercent>=0 {
        t.Fatalf("invalid heldout interpretation: %+v %v",s,err)
    }
}

func TestPowerLearningRequiresTwoTrialsAndLatency(t *testing.T) {
    models:=[]energyModel{
        {1,2,0.006,10},
        {2,2,0.009,6},
        {3,2,0.012,5},
    }
    if choice,ok:=choosePower(models,1.25,true);!ok||choice!=2 {
        t.Fatalf("choice=%d ok=%v",choice,ok)
    }
    models[1].Samples=1
    if _,ok:=choosePower(models,1.25,true);ok {t.Fatal("insufficient data accepted")}
}
