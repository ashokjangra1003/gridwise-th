package main

import (
    "context"
    "net/http"
    "net/http/httptest"
    "testing"
    "time"
)

func TestBatchSameResultsAndFewerRequests(t *testing.T){
    var urls []string
    for i:=0;i<3;i++{
        srv:=httptest.NewServer(workerHandler());defer srv.Close()
        urls=append(urls,srv.URL)
    }
    spec:=traceSpec{"test",0,[]waveSpec{{"light",0,5*time.Second,18,1000},{"heavy",0,5*time.Second,10,2000}}}
    a,err:=runSchedule(context.Background(),urls,spec,"fixed",fixedPlan,nil);if err!=nil{t.Fatal(err)}
    b,err:=runSchedule(context.Background(),urls,spec,"batched",batchedPlan,nil);if err!=nil{t.Fatal(err)}
    if a.Trial.Checksum!=b.Trial.Checksum||a.Trial.Jobs!=28||b.Trial.Jobs!=28||a.Requests!=28||b.Requests!=5{
        t.Fatalf("not equivalent: %+v %+v",a,b)
    }
}
func TestPlanLearningAndDeadlineGuard(t *testing.T){
    candidates:=[]planModel{
        {Plan:fixedPlan,Runs:2,ValidPowerRuns:2,MeanWh:0.02,WorstLatency:1,Ready:true},
        {Plan:batchedPlan,Runs:2,ValidPowerRuns:2,MeanWh:0.018,WorstLatency:1.1,Ready:true},
        {Plan:plan{2,8},Runs:2,ValidPowerRuns:2,MeanWh:0.015,WorstLatency:1.5,Ready:true},
        {Plan:plan{1,8},Runs:2,ValidPowerRuns:2,DeadlineMisses:1,MeanWh:0.01,WorstLatency:4,Ready:false},
    }
    p:=learnProfile("light",candidates)
    m:=schedulerModel{Profiles:[]profileModel{p}}
    if p.Preferred!=(plan{2,8})||m.choose("light",3)!=(plan{2,8}){t.Fatal("minimum eligible energy not selected")}
    if m.choose("light",1.2)!=fixedPlan{t.Fatal("deadline fallback failed")}
    candidates[0].Ready=false
    p=learnProfile("light",candidates)
    if p.Preferred!=fixedPlan{t.Fatal("missing baseline must not imply savings")}
}
func TestRejectOversizeBatch(t *testing.T){
    srv:=httptest.NewServer(workerHandler());defer srv.Close()
    jobs:=make([]job,9);for i:=range jobs{jobs[i]=job{i,1000}}
    if _,err:=callGroup(context.Background(),&http.Client{Timeout:time.Second},srv.URL,jobs,8);err==nil{t.Fatal("oversized group accepted")}
}
func TestTraceLimitsAndNegativeSavings(t *testing.T){
    for _,name:=range []string{"light","heavy","mixed"}{
        s,err:=traceFor(name);if err!=nil{t.Fatal(err)}
        n:=0
        for _,w:=range s.Waves{n+=w.Jobs;if w.Arrival+w.Deadline>s.Horizon{t.Fatal("horizon too short")}}
        if n>maxJobs||s.Horizon<5*time.Second||s.Horizon>=runTimeout{t.Fatal("invalid trace limits")}
    }
    if v:=energyReduction(1,1.2);v==nil||*v>=0{t.Fatal("negative saving suppressed")}
}
