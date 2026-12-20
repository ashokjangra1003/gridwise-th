package main

import (
    "context"
    "encoding/json"
    "errors"
    "flag"
    "fmt"
    "io"
    "math"
    "os"
    "time"
)

type planModel struct {
    Plan plan `json:"plan"`
    Runs int `json:"training_runs"`
    ValidPowerRuns int `json:"valid_power_runs"`
    DeadlineMisses int `json:"deadline_misses"`
    MeanWh float64 `json:"mean_host_cpu_wh,omitempty"`
    WorstLatency float64 `json:"worst_observed_job_latency_seconds"`
    Ready bool `json:"eligible"`
}
type profileModel struct {
    Class string `json:"class"`
    Candidates []planModel `json:"candidates"`
    Preferred plan `json:"preferred"`
    Reason string `json:"reason"`
}
type trainingEvidence struct {
    Trace string `json:"trace"`
    Plan plan `json:"plan"`
    Estimated powerEstimate `json:"energy"`
    Missed int `json:"deadline_misses"`
}
type schedulerModel struct {
    Version string `json:"version"`
    Method string `json:"method"`
    Profiles []profileModel `json:"profiles"`
    Evidence []trainingEvidence `json:"training_evidence"`
}

func learnProfile(class string,candidates []planModel)profileModel{
    p:=profileModel{Class:class,Candidates:candidates,Preferred:fixedPlan,Reason:"Fallback: fixed baseline; inadequate comparative measurements or <2% training improvement."}
    var base *planModel
    for i:=range candidates {if candidates[i].Plan==fixedPlan{base=&candidates[i];break}}
    if base==nil||!base.Ready||base.MeanWh<=0{return p}
    best:=*base
    for _,m:=range candidates{
        if m.Ready&&m.MeanWh<base.MeanWh*0.98&&m.MeanWh<best.MeanWh{best=m}
    }
    if best.Plan!=fixedPlan {
        p.Preferred=best.Plan
        p.Reason="Lowest estimated training CPU Wh among deadline-feasible configurations, with >=2% improvement over fixed baseline."
    }
    return p
}

func (m schedulerModel)choose(class string,slack float64)plan{
    for _,p:=range m.Profiles{
        if p.Class!=class{continue}
        // Recheck measured worst release-to-completion latency against current
        // remaining slack. This conservative check includes calibration queues.
        for _,v:=range p.Candidates{
            if v.Plan==p.Preferred&&v.Ready&&v.WorstLatency<=slack{return p.Preferred}
        }
        var best planModel
        found:=false
        for _,v:=range p.Candidates{
            if v.Ready&&(!found||v.WorstLatency<best.WorstLatency){
                best=v;found=true
            }
        }
        if found{return best.Plan}
        return fixedPlan
    }
    return fixedPlan
}

func openPower(path string)([]powerSample,error){
    f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
    return parsePower(f,time.Local)
}

func scheduleLearn(args []string)error{
    fs:=flag.NewFlagSet("schedule-learn",flag.ContinueOnError)
    input:=fs.String("training","scheduler-training.json","calibration trials")
    logPath:=fs.String("log","scheduler-training-power.txt","host power samples")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("invalid arguments")}
    var training scheduleRuns
    if err:=readJSON(*input,&training);err!=nil{return err}
    if training.Version!=schedulerVersion||len(training.Runs)!=16{return errors.New("incomplete calibration")}
    samples,err:=openPower(*logPath);if err!=nil{return err}
    result:=schedulerModel{Version:schedulerVersion,Method:"Contextual empirical supervised lookup model: observed host CPU Wh and worst job latency by workload class, worker count and bounded HTTP batch size. Training-only choices; independent mixed-arrival evaluation."}
    estimates:=make(map[string]map[plan]*planModel)
    hashes:=map[string]string{}
    for _,class:=range []string{"light","heavy"}{
        estimates[class]=make(map[plan]*planModel)
        for _,p:=range candidatePlans{estimates[class][p]=&planModel{Plan:p}}
    }
    for _,r:=range training.Runs{
        if err:=validateScheduleRun(r);err!=nil{return err}
        if r.Role!="calibration"||estimates[r.Trace]==nil||!validPlan(r.Plan){return errors.New("invalid training configuration")}
        if hashes[r.Trace]!=""&&hashes[r.Trace]!=r.Trial.Checksum{return errors.New("training checksums differ")}
        hashes[r.Trace]=r.Trial.Checksum
        row:=estimates[r.Trace][r.Plan]
        row.Runs++;row.DeadlineMisses+=r.Missed
        for _,w:=range r.Waves{row.WorstLatency=math.Max(row.WorstLatency,w.MaxLatencySeconds)}
        e:=estimate(samples,evaluation{"calibration",r.Trial})
        result.Evidence=append(result.Evidence,trainingEvidence{r.Trace,r.Plan,e,r.Missed})
        if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{
            row.MeanWh+=*e.EstimatedCPUWh;row.ValidPowerRuns++
        }
    }
    for _,class:=range []string{"light","heavy"}{
        var rows []planModel
        for _,p:=range candidatePlans{
            m:=estimates[class][p]
            if m.Runs!=2{return errors.New("unbalanced training")}
            if m.ValidPowerRuns>0{m.MeanWh/=float64(m.ValidPowerRuns)}
            m.Ready=m.ValidPowerRuns==2&&m.DeadlineMisses==0&&m.MeanWh>0&&m.WorstLatency>0
            rows=append(rows,*m)
        }
        result.Profiles=append(result.Profiles,learnProfile(class,rows))
    }
    return printJSON(result)
}

func validateModel(m schedulerModel)error{
    if m.Version!=schedulerVersion||len(m.Profiles)!=2{return errors.New("model version or profile mismatch")}
    classes:=map[string]bool{}
    for _,p:=range m.Profiles{
        if (p.Class!="light"&&p.Class!="heavy")||classes[p.Class]||!validPlan(p.Preferred)||len(p.Candidates)!=len(candidatePlans){return errors.New("invalid profile")}
        classes[p.Class]=true
        plans:=map[plan]bool{}
        for _,v:=range p.Candidates{
            if !validPlan(v.Plan)||plans[v.Plan]||v.Runs!=2||v.ValidPowerRuns<0||v.ValidPowerRuns>2||
                v.DeadlineMisses<0||!isFinite(v.MeanWh)||!isFinite(v.WorstLatency)||v.MeanWh<0||v.WorstLatency<0||
                (v.Ready&&(v.ValidPowerRuns!=2||v.DeadlineMisses!=0||v.MeanWh<=0||v.WorstLatency<=0)){
                return errors.New("invalid trained candidate")
            }
            plans[v.Plan]=true
        }
        expected:=learnProfile(p.Class,p.Candidates)
        if expected.Preferred!=p.Preferred{return errors.New("preferred plan does not match training rule")}
    }
    return nil
}

func scheduleEval(args []string)error{
    fs:=flag.NewFlagSet("schedule-eval",flag.ContinueOnError)
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("supply model JSON on stdin")}
    var model schedulerModel
    if err:=json.NewDecoder(io.LimitReader(os.Stdin,4*1024*1024)).Decode(&model);err!=nil{return err}
    if err:=validateModel(model);err!=nil{return err}
    ctx,cancel:=context.WithTimeout(context.Background(),4*time.Minute);defer cancel()
    spec,_:=traceFor("mixed")
    report:=scheduleRuns{Version:schedulerVersion,Note:"Fresh mixed trace, two repeats per arm, reverse order on second repeat. Fixed horizon includes idle energy and any backlog."}
    hash:=""
    for repeat:=0;repeat<2;repeat++{
        roles:=[]string{"fixed","batched","adaptive"}
        if repeat==1{roles[0],roles[2]=roles[2],roles[0]}
        for _,role:=range roles{
            p:=fixedPlan
            var choose chooseFunc
            if role=="batched"{p=batchedPlan}
            if role=="adaptive"{choose=model.choose}
            r,err:=runSchedule(ctx,workerURLs,spec,role,p,choose);if err!=nil{return err}
            if hash!=""&&hash!=r.Trial.Checksum{return errors.New("evaluation output checksums differ")}
            hash=r.Trial.Checksum
            report.Runs=append(report.Runs,r);progress(r)
            for _,w:=range r.Waves{
                fmt.Fprintf(os.Stderr,"  %s: %d workers, %d jobs/request; %d late\n",w.Class,w.Plan.Workers,w.Plan.Batch,w.Missed)
            }
            if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
        }
    }
    return printJSON(report)
}

type energyEvaluation struct {
    Role string `json:"role"`
    Energy powerEstimate `json:"host_cpu_energy"`
    Misses int `json:"deadline_misses"`
    Requests int `json:"http_requests"`
    Plans []waveResult `json:"wave_decisions"`
}
type armSummary struct {
    Role string `json:"role"`
    Runs int `json:"runs"`
    ValidPowerRuns int `json:"valid_power_runs"`
    Jobs int `json:"completed_jobs_across_runs"`
    Misses int `json:"deadline_misses"`
    MeanRequests float64 `json:"mean_http_requests"`
    MeanWh *float64 `json:"mean_estimated_host_cpu_wh,omitempty"`
    WorstLatency float64 `json:"worst_job_latency_seconds"`
    CPUWhPerJob *float64 `json:"estimated_host_cpu_wh_per_job,omitempty"`
}
type schedulerReport struct {
    Version string `json:"version"`
    Source string `json:"source"`
    Caveat string `json:"limitations"`
    Trials []energyEvaluation `json:"evaluation_trials"`
    Arms []armSummary `json:"arms"`
    AdaptivePlansVary bool `json:"adaptive_uses_multiple_plans"`
    AdaptiveSameAsFixed bool `json:"adaptive_same_as_fixed"`
    AdaptiveSameAsBatched bool `json:"adaptive_same_as_batched"`
    BatchedVsFixed *float64 `json:"batched_vs_fixed_estimated_cpu_wh_reduction_percent,omitempty"`
    AdaptiveVsFixed *float64 `json:"adaptive_vs_fixed_estimated_cpu_wh_reduction_percent,omitempty"`
    AdaptiveVsBatched *float64 `json:"adaptive_vs_batched_estimated_cpu_wh_reduction_percent,omitempty"`
    Note string `json:"note"`
}

func energyReduction(base,next float64)*float64{
    if base<=0||!isFinite(base)||!isFinite(next)||next<0{return nil}
    v:=100*(1-next/base);return &v
}

func scheduleReport(args []string)error{
    fs:=flag.NewFlagSet("schedule-report",flag.ContinueOnError)
    filename:=fs.String("evaluation","scheduler-evaluation.json","held-out trace output")
    logPath:=fs.String("log","scheduler-eval-power.txt","host power samples")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("invalid arguments")}
    var ev scheduleRuns
    if err:=readJSON(*filename,&ev);err!=nil{return err}
    if ev.Version!=schedulerVersion||len(ev.Runs)!=6{return errors.New("need full independent evaluation")}
    samples,err:=openPower(*logPath);if err!=nil{return err}
    report:=schedulerReport{Version:schedulerVersion,Source:"Mac host CPU power estimates integrated over fixed-horizon mixed traces",Caveat:"Not wall electricity, container-only energy, or cooling measurements. Small experiment: background load, temperature, timestamps, and sampling can dominate differences. Signed reductions can be negative. Repeat on new traces.",AdaptiveSameAsFixed:true,AdaptiveSameAsBatched:true}
    arms:=map[string]*armSummary{}
    energyTotals:=map[string]float64{}
    allPlans:=map[plan]bool{}
    for _,role:=range []string{"fixed","batched","adaptive"}{arms[role]=&armSummary{Role:role}}
    hash:=""
    for _,r:=range ev.Runs{
        if err:=validateScheduleRun(r);err!=nil{return err}
        a:=arms[r.Role]
        if a==nil||r.Trace!="mixed"||(r.Role=="fixed"&&r.Plan!=fixedPlan)||(r.Role=="batched"&&r.Plan!=batchedPlan){
            return errors.New("invalid evaluation configuration")
        }
        if hash!=""&&hash!=r.Trial.Checksum{return errors.New("evaluation checksum mismatch")};hash=r.Trial.Checksum
        e:=estimate(samples,evaluation{r.Role,r.Trial})
        report.Trials=append(report.Trials,energyEvaluation{r.Role,e,r.Missed,r.Requests,r.Waves})
        a.Runs++;a.Jobs+=r.Trial.Jobs;a.Misses+=r.Missed;a.MeanRequests+=float64(r.Requests)
        if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{
            a.ValidPowerRuns++;energyTotals[r.Role]+=*e.EstimatedCPUWh
        }
        for _,w:=range r.Waves{
            a.WorstLatency=math.Max(a.WorstLatency,w.MaxLatencySeconds)
            if r.Role=="adaptive"{
                allPlans[w.Plan]=true
                if w.Plan!=fixedPlan{report.AdaptiveSameAsFixed=false}
                if w.Plan!=batchedPlan{report.AdaptiveSameAsBatched=false}
            }
        }
    }
    report.AdaptivePlansVary=len(allPlans)>1
    for _,role:=range []string{"fixed","batched","adaptive"}{
        a:=arms[role]
        if a.Runs!=2{return errors.New("unbalanced evaluation")}
        a.MeanRequests/=float64(a.Runs)
        if a.ValidPowerRuns==a.Runs{
            wh:=energyTotals[role]/float64(a.Runs)
            perJob:=energyTotals[role]/float64(a.Jobs)
            a.MeanWh=&wh;a.CPUWhPerJob=&perJob
        }
        report.Arms=append(report.Arms,*a)
    }
    fixed,batched,adaptive:=arms["fixed"],arms["batched"],arms["adaptive"]
    comparable:=func(a,b *armSummary)bool{return a.MeanWh!=nil&&b.MeanWh!=nil&&a.Misses==0&&b.Misses==0&&a.Jobs==b.Jobs}
    if comparable(fixed,batched){report.BatchedVsFixed=energyReduction(*fixed.MeanWh,*batched.MeanWh)}
    if !report.AdaptiveSameAsFixed&&comparable(fixed,adaptive){report.AdaptiveVsFixed=energyReduction(*fixed.MeanWh,*adaptive.MeanWh)}
    if !report.AdaptiveSameAsBatched&&comparable(batched,adaptive){report.AdaptiveVsBatched=energyReduction(*batched.MeanWh,*adaptive.MeanWh)}
    report.Note="Reductions are reported only for complete matched comparisons with no deadline misses and different policies. If adaptive uses the same plans as a fixed arm, differences against that arm are repeatability/noise; no adaptive benefit established."
    return printJSON(report)
}
