package main

import (
    "bytes"
    "context"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "errors"
    "flag"
    "fmt"
    "io"
    "math"
    "net/http"
    "os"
    "sort"
    "sync"
    "time"
)

const schedulerVersion = "gridwise-arrivals-v1"
const maxBatch = 8

type plan struct {
    Workers int `json:"workers"`
    Batch int `json:"jobs_per_request"`
}
var fixedPlan = plan{3,1}
var batchedPlan = plan{3,8}
var candidatePlans = []plan{fixedPlan,batchedPlan,{2,8},{1,8}}
func validPlan(p plan) bool {
    for _,v:=range candidatePlans {if p==v{return true}}
    return false
}
type batchReply struct {
    Results []jobResult `json:"results"`
    CPUSeconds float64 `json:"cpu_seconds"`
}

// Same deterministic work as /job, but with a bounded group of jobs and one
// HTTP round trip. The shared slot prevents overlapping worker requests.
func batchHandler(slot chan struct{}) http.HandlerFunc {
    return func(w http.ResponseWriter,r *http.Request) {
        if r.Method!=http.MethodPost {http.Error(w,"POST required",405);return}
        var jobs []job
        if err:=json.NewDecoder(http.MaxBytesReader(w,r.Body,4096)).Decode(&jobs);err!=nil||len(jobs)<1||len(jobs)>maxBatch {
            http.Error(w,"invalid group",400);return
        }
        ids:=map[int]bool{}
        for _,j:=range jobs {
            if j.ID<0||j.ID>=maxJobs||ids[j.ID]||!validWork(1,j.Rounds) {
                http.Error(w,"invalid job",400);return
            }
            ids[j.ID]=true
        }
        select {
        case slot<-struct{}{}: defer func(){<-slot}()
        default: http.Error(w,"worker busy",429);return
        }
        ctx,cancel:=context.WithTimeout(r.Context(),15*time.Second);defer cancel()
        before,err:=processCPU();if err!=nil{http.Error(w,"CPU accounting unavailable",500);return}
        reply:=batchReply{}
        for _,j:=range jobs {
            d,err:=compute(ctx,j);if err!=nil{http.Error(w,"group cancelled",408);return}
            reply.Results=append(reply.Results,jobResult{ID:j.ID,Digest:d})
        }
        after,err:=processCPU();if err!=nil||after<before{http.Error(w,"CPU accounting unavailable",500);return}
        reply.CPUSeconds=after-before
        w.Header().Set("Content-Type","application/json")
        _=json.NewEncoder(w).Encode(reply)
    }
}

func callGroup(ctx context.Context,client *http.Client,url string,jobs []job,batch int)(batchReply,error){
    if batch==1 {
        if len(jobs)!=1{return batchReply{},errors.New("invalid singleton")}
        v,err:=callWorker(ctx,client,url,jobs[0])
        return batchReply{Results:[]jobResult{v},CPUSeconds:v.CPUSeconds},err
    }
    var v batchReply
    b,err:=json.Marshal(jobs);if err!=nil{return v,err}
    req,err:=http.NewRequestWithContext(ctx,http.MethodPost,url+"/batch",bytes.NewReader(b));if err!=nil{return v,err}
    req.Header.Set("Content-Type","application/json")
    resp,err:=client.Do(req);if err!=nil{return v,err};defer resp.Body.Close()
    if resp.StatusCode!=200{return v,fmt.Errorf("batch worker returned %s",resp.Status)}
    if err=json.NewDecoder(io.LimitReader(resp.Body,16384)).Decode(&v);err!=nil{return v,err}
    if !isFinite(v.CPUSeconds)||v.CPUSeconds<0||len(v.Results)!=len(jobs){return v,errors.New("invalid batch reply")}
    for i,r:=range v.Results{
        d,err:=hex.DecodeString(r.Digest)
        if err!=nil||len(d)!=32||r.ID!=jobs[i].ID{return v,errors.New("invalid batch result")}
    }
    return v,nil
}

type waveSpec struct {
    Class string
    Arrival time.Duration
    Deadline time.Duration // relative to arrival
    Jobs int
    Rounds int
}
type traceSpec struct {Name string; Horizon time.Duration; Waves []waveSpec}

func traceFor(name string)(traceSpec,error){
    s:=time.Second
    light:=func(at time.Duration)waveSpec{return waveSpec{"light",at,3*s,120,1000}}
    heavy:=func(at time.Duration)waveSpec{return waveSpec{"heavy",at,12*s,360,60000}}
    switch name {
    case "light":return traceSpec{name,9*s,[]waveSpec{light(0),light(2*s),light(4*s),light(6*s)}},nil
    case "heavy":return traceSpec{name,17*s,[]waveSpec{heavy(0),heavy(5*s)}},nil
    case "mixed":return traceSpec{name,17*s,[]waveSpec{light(0),light(2*s),heavy(4*s),light(10*s)}},nil
    default:return traceSpec{},errors.New("unknown trace")
    }
}

type waveResult struct {
    Class string `json:"class"`
    Jobs int `json:"jobs"`
    Rounds int `json:"rounds_per_job"`
    ArrivalOffsetSeconds float64 `json:"arrival_offset_seconds"`
    DeadlineSeconds float64 `json:"deadline_seconds_after_arrival"`
    Plan plan `json:"plan"`
    QueueSeconds float64 `json:"queue_seconds"`
    MaxLatencySeconds float64 `json:"max_job_latency_seconds"`
    Missed int `json:"missed_jobs"`
    Requests int `json:"http_requests"`
    WorkerCPUSeconds float64 `json:"worker_cpu_seconds"`
}
type scheduleRun struct {
    Role string `json:"role"`
    Trace string `json:"trace"`
    Plan plan `json:"fixed_plan"`
    Trial trial `json:"trial"`
    Waves []waveResult `json:"waves"`
    Missed int `json:"missed_jobs"`
    Requests int `json:"http_requests"`
}
type scheduleRuns struct {
    Version string `json:"version"`
    Note string `json:"note"`
    Runs []scheduleRun `json:"runs"`
}

type completion struct {Result jobResult; At time.Time}
type completedGroup struct {Values []jobResult; At time.Time; CPU float64}

func dispatchWave(parent context.Context,client *http.Client,urls []string,jobs []job,p plan)([]completion,float64,error){
    if !validPlan(p)||len(urls)<p.Workers||len(jobs)<1||len(jobs)>maxJobs{return nil,0,errors.New("invalid dispatch")}
    ctx,cancel:=context.WithCancel(parent);defer cancel()
    queue:=make(chan []job,len(jobs));out:=make(chan completedGroup,len(jobs));errCh:=make(chan error,p.Workers)
    for i:=0;i<len(jobs);i+=p.Batch {
        j:=i+p.Batch;if j>len(jobs){j=len(jobs)}
        queue<-jobs[i:j]
    }
    close(queue)
    var wg sync.WaitGroup
    for i:=0;i<p.Workers;i++{
        wg.Add(1)
        go func(url string){
            defer wg.Done()
            for group:=range queue {
                if ctx.Err()!=nil{return}
                reply,err:=callGroup(ctx,client,url,group,p.Batch)
                if err!=nil{errCh<-err;cancel();return}
                out<-completedGroup{reply.Results,time.Now(),reply.CPUSeconds}
            }
        }(urls[i])
    }
    wg.Wait();close(out);close(errCh)
    for err:=range errCh{return nil,0,err}
    if err:=ctx.Err();err!=nil{return nil,0,err}
    all:=make([]completion,0,len(jobs));cpu:=0.0
    for g:=range out {
        cpu+=g.CPU
        for _,r:=range g.Values{all=append(all,completion{r,g.At})}
    }
    if len(all)!=len(jobs){return nil,0,errors.New("missing replies")}
    sort.Slice(all,func(i,j int)bool{return all[i].Result.ID<all[j].Result.ID})
    for i,v:=range all{
        if v.Result.ID!=jobs[i].ID{return nil,0,errors.New("duplicate/missing ID")}
    }
    return all,cpu,nil
}

func waitUntil(ctx context.Context,t time.Time)error{
    if ctx.Err()!=nil{return ctx.Err()}
    d:=time.Until(t);if d<=0{return nil}
    timer:=time.NewTimer(d);defer timer.Stop()
    select{case<-timer.C:return nil;case<-ctx.Done():return ctx.Err()}
}

type chooseFunc func(class string,slackSeconds float64)plan
func runSchedule(parent context.Context, urls []string, spec traceSpec,role string,fixed plan,choose chooseFunc)(scheduleRun,error){
    r:=scheduleRun{Role:role,Trace:spec.Name,Plan:fixed}
    ctx,cancel:=context.WithTimeout(parent,runTimeout);defer cancel()
    tr:=&http.Transport{MaxIdleConns:3,MaxIdleConnsPerHost:1,IdleConnTimeout:20*time.Second}
    defer tr.CloseIdleConnections()
    client:=&http.Client{Transport:tr,Timeout:20*time.Second,CheckRedirect:func(_ *http.Request,_ []*http.Request)error{return http.ErrUseLastResponse}}
    nextID:=0
    checksum:=sha256.New()
    r.Trial.Start=time.Now().UTC()
    for _,wave:=range spec.Waves{
        release:=r.Trial.Start.Add(wave.Arrival)
        due:=release.Add(wave.Deadline)
        if err:=waitUntil(ctx,release);err!=nil{return r,err}
        p:=fixed
        if choose!=nil{p=choose(wave.Class,time.Until(due).Seconds())}
        if !validPlan(p)||nextID+wave.Jobs>maxJobs{return r,errors.New("wave exceeds bounds")}
        row:=waveResult{Class:wave.Class,Jobs:wave.Jobs,Rounds:wave.Rounds,ArrivalOffsetSeconds:wave.Arrival.Seconds(),DeadlineSeconds:wave.Deadline.Seconds(),Plan:p}
        row.QueueSeconds=math.Max(0,time.Since(release).Seconds())
        jobs:=make([]job,wave.Jobs)
        for i:=range jobs{jobs[i]=job{nextID+i,wave.Rounds}}
        all,cpu,err:=dispatchWave(ctx,client,urls,jobs,p);if err!=nil{return r,err}
        row.WorkerCPUSeconds=cpu
        for _,done:=range all{
            _,_=io.WriteString(checksum,done.Result.Digest)
            row.MaxLatencySeconds=math.Max(row.MaxLatencySeconds,done.At.Sub(release).Seconds())
            if done.At.After(due){row.Missed++}
        }
        row.Requests=(wave.Jobs+p.Batch-1)/p.Batch
        r.Requests+=row.Requests;r.Missed+=row.Missed
        r.Trial.WorkerCPUSeconds+=cpu
        if p.Workers>r.Trial.Workers{r.Trial.Workers=p.Workers}
        r.Waves=append(r.Waves,row);nextID+=wave.Jobs
    }
    // Count idle time through the same fixed observation horizon across arms.
    if err:=waitUntil(ctx,r.Trial.Start.Add(spec.Horizon));err!=nil{return r,err}
    r.Trial.End=time.Now().UTC()
    r.Trial.WallSeconds=r.Trial.End.Sub(r.Trial.Start).Seconds()
    r.Trial.Jobs=nextID;r.Trial.Checksum=hex.EncodeToString(checksum.Sum(nil))
    return r,nil
}

func isFinite(x float64)bool{return !math.IsNaN(x)&&!math.IsInf(x,0)}

func validateScheduleRun(r scheduleRun)error{
    spec,err:=traceFor(r.Trace);if err!=nil{return err}
    if len(r.Trial.Checksum)!=64||len(r.Waves)!=len(spec.Waves)||!r.Trial.End.After(r.Trial.Start)||
        r.Trial.End.Sub(r.Trial.Start)<spec.Horizon||r.Trial.End.Sub(r.Trial.Start)>runTimeout+time.Second{
        return errors.New("invalid trace interval/results")
    }
    if _,err=hex.DecodeString(r.Trial.Checksum);err!=nil{return err}
    total,misses,requests:=0,0,0
    for i,w:=range r.Waves{
        s:=spec.Waves[i]
        if w.Class!=s.Class||w.Jobs!=s.Jobs||w.Rounds!=s.Rounds||w.ArrivalOffsetSeconds!=s.Arrival.Seconds()||
            w.DeadlineSeconds!=s.Deadline.Seconds()||!validPlan(w.Plan)||w.Missed<0||w.Missed>w.Jobs||
            !isFinite(w.MaxLatencySeconds)||w.MaxLatencySeconds<0||w.Requests!=(w.Jobs+w.Plan.Batch-1)/w.Plan.Batch{
            return errors.New("invalid wave metadata")
        }
        if r.Role!="adaptive"&&w.Plan!=r.Plan{return errors.New("fixed configuration changed")}
        total+=w.Jobs;misses+=w.Missed;requests+=w.Requests
    }
    if total!=r.Trial.Jobs||misses!=r.Missed||requests!=r.Requests{return errors.New("invalid totals")}
    return nil
}

func progress(r scheduleRun){
    fmt.Fprintf(os.Stderr,"%s %s: %d jobs, %d requests, %d deadline misses, %.2fs\n",r.Role,r.Trace,r.Trial.Jobs,r.Requests,r.Missed,r.Trial.WallSeconds)
}

func scheduleCalibrate(args []string)error{
    fs:=flag.NewFlagSet("schedule-calibrate",flag.ContinueOnError)
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("no positional arguments")}
    ctx,cancel:=context.WithTimeout(context.Background(),6*time.Minute);defer cancel()
    report:=scheduleRuns{Version:schedulerVersion,Note:"Two calibration repetitions per plan and trace class; independent energy evaluation follows."}
    hashes:=map[string]string{}
    for repeat:=0;repeat<2;repeat++{
        for _,name:=range []string{"light","heavy"}{
            spec,_:=traceFor(name)
            for i:=0;i<len(candidatePlans);i++{
                index:=i;if repeat==1{index=len(candidatePlans)-1-i}
                p:=candidatePlans[index]
                r,err:=runSchedule(ctx,workerURLs,spec,"calibration",p,nil);if err!=nil{return err}
                if hashes[name]!=""&&hashes[name]!=r.Trial.Checksum{return errors.New("training checksums differ")}
                hashes[name]=r.Trial.Checksum
                report.Runs=append(report.Runs,r);progress(r)
                if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
            }
        }
    }
    return printJSON(report)
}
