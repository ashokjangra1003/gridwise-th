package main

import (
    "context"
    "encoding/hex"
    "encoding/json"
    "errors"
    "flag"
    "fmt"
    "io"
    "math"
    "math/rand"
    "os"
    "time"
)

const v3Version = "gridwise-context-v3"
const calibrationRepeats=2
const evalBlocks=10
var v3Classes=[]string{"light","interactive","heavy"}
var v3Arms=[]string{"fixed","strongest_static","adaptive"}

func v3Wave(class string,at time.Duration)waveSpec{
    switch class{
    case "light":return waveSpec{class,at,3*time.Second,120,1000}
    case "interactive":return waveSpec{class,at,750*time.Millisecond,120,12000}
    case "heavy":return waveSpec{class,at,12*time.Second,360,60000}
    default:panic("invalid internal class")
    }
}

func v3TrainingTrace(class string)(traceSpec,error){
    s:=time.Second
    switch class{
    case "light","interactive":
        return traceSpec{class,9*s,[]waveSpec{v3Wave(class,0),v3Wave(class,2*s),v3Wave(class,4*s),v3Wave(class,6*s)}},nil
    case "heavy":
        return traceSpec{class,17*s,[]waveSpec{v3Wave(class,0),v3Wave(class,5*s)}},nil
    default:return traceSpec{},errors.New("unknown calibration profile")
    }
}

// Fresh mixed traces reorder classes and vary burst arrival. The same trace
// is played identically in each arm of a block. Each has 720 jobs.
func v3MixedTrace(block int)(traceSpec,error){
    if block<1||block>evalBlocks{return traceSpec{},errors.New("invalid block")}
    s:=time.Second
    var waves []waveSpec
    switch (block-1)%5{
    case 0:waves=[]waveSpec{v3Wave("light",0),v3Wave("interactive",2*s),v3Wave("heavy",4*s),v3Wave("interactive",11*s)}
    case 1:waves=[]waveSpec{v3Wave("interactive",0),v3Wave("heavy",2*s),v3Wave("light",9*s),v3Wave("light",12*s)}
    case 2:waves=[]waveSpec{v3Wave("light",0),v3Wave("light",2*s),v3Wave("interactive",4*s),v3Wave("heavy",6*s)}
    case 3:waves=[]waveSpec{v3Wave("heavy",0),v3Wave("interactive",7*s),v3Wave("light",9*s),v3Wave("interactive",11*s)}
    case 4:waves=[]waveSpec{v3Wave("interactive",0),v3Wave("interactive",2*s),v3Wave("heavy",4*s),v3Wave("light",12*s)}
    }
    return traceSpec{fmt.Sprintf("mixed-%02d",block),18*s,waves},nil
}

type v3Record struct{
    Block int `json:"block"`
    Run scheduleRun `json:"run"`
}
type v3RunFile struct{
    Version string `json:"version"`
    Phase string `json:"phase"`
    Seed int64 `json:"order_seed"`
    Static plan `json:"strongest_static_plan"`
    Records []v3Record `json:"records"`
    Model *v3Model `json:"model,omitempty"`
}

func v3ValidateRun(r scheduleRun,spec traceSpec)error{
    if r.Trace!=spec.Name||len(r.Waves)!=len(spec.Waves)||len(r.Trial.Checksum)!=64||
        r.Trial.End.Sub(r.Trial.Start)<spec.Horizon||r.Trial.End.Sub(r.Trial.Start)>runTimeout+time.Second||
        !isFinite(r.Trial.WorkerCPUSeconds)||r.Trial.WorkerCPUSeconds<0{
        return errors.New("invalid trace results or timing")
    }
    if _,err:=hex.DecodeString(r.Trial.Checksum);err!=nil{return err}
    jobs,miss,requests:=0,0,0
    for i,w:=range r.Waves{
        v:=spec.Waves[i]
        if w.Class!=v.Class||w.Jobs!=v.Jobs||w.Rounds!=v.Rounds||
            w.ArrivalOffsetSeconds!=v.Arrival.Seconds()||w.DeadlineSeconds!=v.Deadline.Seconds()||
            !validPlan(w.Plan)||w.Missed<0||w.Missed>w.Jobs||
            !isFinite(w.MaxLatencySeconds)||w.MaxLatencySeconds<0||
            !isFinite(w.QueueSeconds)||w.QueueSeconds<0||w.Requests!=(w.Jobs+w.Plan.Batch-1)/w.Plan.Batch{
            return errors.New("wave metadata mismatch")
        }
        if r.Role!="adaptive"&&w.Plan!=r.Plan{return errors.New("fixed plan changed")}
        jobs+=w.Jobs;miss+=w.Missed;requests+=w.Requests
    }
    if jobs!=r.Trial.Jobs||miss!=r.Missed||requests!=r.Requests{return errors.New("inconsistent run totals")}
    return nil
}

func v3Calibrate(args []string)error{
    fs:=flag.NewFlagSet("v3-calibrate",flag.ContinueOnError)
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    ctx,cancel:=context.WithTimeout(context.Background(),8*time.Minute);defer cancel()
    seed:=int64(37103)
    rng:=rand.New(rand.NewSource(seed))
    f:=v3RunFile{Version:v3Version,Phase:"calibration",Seed:seed}
    hashes:=map[string]string{}
    for repeat:=0;repeat<calibrationRepeats;repeat++{
        for _,class:=range v3Classes{
            spec,_:=v3TrainingTrace(class)
            for _,i:=range rng.Perm(len(candidatePlans)){
                p:=candidatePlans[i]
                r,err:=runSchedule(ctx,workerURLs,spec,"calibration",p,nil);if err!=nil{return err}
                if hashes[class]!=""&&hashes[class]!=r.Trial.Checksum{return errors.New("calibration checksum mismatch")}
                hashes[class]=r.Trial.Checksum
                f.Records=append(f.Records,v3Record{repeat+1,r})
                fmt.Fprintf(os.Stderr,"train %d/%d %s %dx%d: %d jobs, %d misses, %.2fs\n",len(f.Records),len(v3Classes)*len(candidatePlans)*calibrationRepeats,class,p.Workers,p.Batch,r.Trial.Jobs,r.Missed,r.Trial.WallSeconds)
                if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
            }
        }
    }
    return printJSON(f)
}

type v3Model struct{
    Version string `json:"version"`
    Method string `json:"method"`
    Profiles []profileModel `json:"profiles"`
    StrongestStatic plan `json:"strongest_static_plan"`
    StaticReason string `json:"static_selection_reason"`
    Evidence []trainingEvidence `json:"training_evidence"`
}

func bestStatic(profiles []profileModel)(plan,string){
    // Predeclared equal profile weights: minimize the sum of the expected
    // energy per calibration trace, only if every profile meets deadlines.
    best:=fixedPlan;cost:=math.Inf(1)
    for _,p:=range candidatePlans{
        e:=0.0;complete:=true
        for _,profile:=range profiles{
            found:=false
            for _,m:=range profile.Candidates{
                if m.Plan==p&&m.Ready{found=true;e+=m.MeanWh;break}
            }
            if !found{complete=false;break}
        }
        if complete&&e<cost{best=p;cost=e}
    }
    if math.IsInf(cost,1){return fixedPlan,"No static plan had adequate energy data and zero misses across every profile; fixed fallback."}
    return best,"Minimum sum of calibration CPU Wh across all three equally weighted profile traces, with zero deadline misses."
}

func v3Learn(args []string)error{
    fs:=flag.NewFlagSet("v3-learn",flag.ContinueOnError)
    input:=fs.String("training","v3-training.json","calibration output")
    raw:=fs.String("log","v3-training-power.txt","host power log")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    var f v3RunFile
    if err:=readJSON(*input,&f);err!=nil{return err}
    if f.Version!=v3Version||f.Phase!="calibration"||len(f.Records)!=len(v3Classes)*len(candidatePlans)*calibrationRepeats{return errors.New("incomplete v3 calibration")}
    samples,err:=openPower(*raw);if err!=nil{return err}
    m:=v3Model{Version:v3Version,Method:"Three-context empirical energy and latency predictor; choose feasible plan at each arrival using remaining deadline slack. No future arrival forecast or neural network. Held-out randomized block evaluation."}
    rows:=map[string]map[plan]*planModel{}
    for _,class:=range v3Classes{
        rows[class]=map[plan]*planModel{}
        for _,p:=range candidatePlans{rows[class][p]=&planModel{Plan:p}}
    }
    hashes:=map[string]string{}
    seen:=map[string]bool{}
    for _,rec:=range f.Records{
        r:=rec.Run
        spec,err:=v3TrainingTrace(r.Trace);if err!=nil{return err}
        if err=v3ValidateRun(r,spec);err!=nil{return err}
        if r.Role!="calibration"||!validPlan(r.Plan)||rec.Block<1||rec.Block>calibrationRepeats{return errors.New("invalid training record")}
        key:=fmt.Sprintf("%d/%s/%d/%d",rec.Block,r.Trace,r.Plan.Workers,r.Plan.Batch)
        if seen[key]{return errors.New("duplicate calibration record")};seen[key]=true
        if hashes[r.Trace]!=""&&hashes[r.Trace]!=r.Trial.Checksum{return errors.New("calibration output mismatch")}
        hashes[r.Trace]=r.Trial.Checksum
        a:=rows[r.Trace][r.Plan];a.Runs++;a.DeadlineMisses+=r.Missed
        for _,w:=range r.Waves{a.WorstLatency=math.Max(a.WorstLatency,w.MaxLatencySeconds)}
        e:=estimate(samples,evaluation{"calibration",r.Trial})
        m.Evidence=append(m.Evidence,trainingEvidence{r.Trace,r.Plan,e,r.Missed})
        if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{a.ValidPowerRuns++;a.MeanWh+=*e.EstimatedCPUWh}
    }
    for _,class:=range v3Classes{
        var candidates []planModel
        for _,p:=range candidatePlans{
            a:=rows[class][p]
            if a.Runs!=calibrationRepeats{return errors.New("unbalanced calibration")}
            if a.ValidPowerRuns>0{a.MeanWh/=float64(a.ValidPowerRuns)}
            a.Ready=a.ValidPowerRuns==calibrationRepeats&&a.DeadlineMisses==0&&a.MeanWh>0&&a.WorstLatency>0
            candidates=append(candidates,*a)
        }
        m.Profiles=append(m.Profiles,learnProfile(class,candidates))
    }
    m.StrongestStatic,m.StaticReason=bestStatic(m.Profiles)
    return printJSON(m)
}

func v3ValidateModel(m v3Model)error{
    if m.Version!=v3Version||len(m.Profiles)!=len(v3Classes)||!validPlan(m.StrongestStatic){return errors.New("invalid v3 model")}
    for i,p:=range m.Profiles{
        if p.Class!=v3Classes[i]||len(p.Candidates)!=len(candidatePlans)||!validPlan(p.Preferred){return errors.New("invalid profile")}
        for j,a:=range p.Candidates{
            if a.Plan!=candidatePlans[j]||a.Runs!=calibrationRepeats||a.ValidPowerRuns<0||a.ValidPowerRuns>a.Runs||
                a.DeadlineMisses<0||!isFinite(a.MeanWh)||a.MeanWh<0||!isFinite(a.WorstLatency)||a.WorstLatency<0{
                return errors.New("invalid fitted parameters")
            }
            eligible:=a.ValidPowerRuns==calibrationRepeats&&a.DeadlineMisses==0&&a.MeanWh>0&&a.WorstLatency>0
            if a.Ready!=eligible{return errors.New("misstated eligibility")}
        }
        if learnProfile(p.Class,p.Candidates).Preferred!=p.Preferred{return errors.New("invalid fitted plan")}
    }
    if p,_:=bestStatic(m.Profiles);p!=m.StrongestStatic{return errors.New("invalid static comparator")}
    return nil
}

func v3Eval(args []string)error{
    fs:=flag.NewFlagSet("v3-eval",flag.ContinueOnError)
    seed:=fs.Int64("seed",37104,"predeclared randomization seed")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("supply model on stdin")}
    var m v3Model
    if err:=json.NewDecoder(io.LimitReader(os.Stdin,4*1024*1024)).Decode(&m);err!=nil{return err}
    if err:=v3ValidateModel(m);err!=nil{return err}
    ctx,cancel:=context.WithTimeout(context.Background(),12*time.Minute);defer cancel()
    rng:=rand.New(rand.NewSource(*seed))
    f:=v3RunFile{Version:v3Version,Phase:"evaluation",Seed:*seed,Static:m.StrongestStatic,Model:&m}
    policy:=schedulerModel{Profiles:m.Profiles}
    for block:=1;block<=evalBlocks;block++{
        spec,_:=v3MixedTrace(block)
        hash:=""
        for _,i:=range rng.Perm(len(v3Arms)){
            role:=v3Arms[i]
            p:=fixedPlan
            var choose chooseFunc
            if role=="strongest_static"{p=m.StrongestStatic}
            if role=="adaptive"{choose=policy.choose}
            r,err:=runSchedule(ctx,workerURLs,spec,role,p,choose);if err!=nil{return err}
            if hash!=""&&hash!=r.Trial.Checksum{return errors.New("block checksums differ")}
            hash=r.Trial.Checksum
            f.Records=append(f.Records,v3Record{block,r})
            fmt.Fprintf(os.Stderr,"block %02d/%02d %s: %d jobs, %d requests, %d late, %.2fs\n",block,evalBlocks,role,r.Trial.Jobs,r.Requests,r.Missed,r.Trial.WallSeconds)
            if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
        }
    }
    return printJSON(f)
}
