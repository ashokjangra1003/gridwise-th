package main

import (
    "errors"
    "flag"
    "fmt"
    "math"
    "math/rand"
    "sort"
    "time"
)

type v3Observation struct{
    Block int `json:"block"`
    Role string `json:"role"`
    Energy powerEstimate `json:"host_cpu_energy"`
    Misses int `json:"deadline_misses"`
    Requests int `json:"http_requests"`
    Plans []plan `json:"wave_plans"`
    WorstLatency float64 `json:"worst_job_latency_seconds"`
}
type v3ArmSummary struct{
    Role string `json:"role"`
    Runs int `json:"runs"`
    ValidPowerRuns int `json:"valid_power_runs"`
    CompletedJobs int `json:"completed_jobs"`
    Misses int `json:"deadline_misses"`
    MeanWh *float64 `json:"mean_estimated_host_cpu_wh,omitempty"`
    MeanRequests float64 `json:"mean_http_requests"`
    WorstLatency float64 `json:"worst_job_latency_seconds"`
}
type v3Pair struct{Base,Alternative float64}
type v3Contrast struct{
    Baseline string `json:"baseline"`
    Alternative string `json:"alternative"`
    MatchedBlocks int `json:"complete_deadline_feasible_blocks"`
    RequiredBlocks int `json:"required_blocks"`
    DifferentPolicyBlocks int `json:"different_policy_blocks"`
    Wins int `json:"blocks_with_lower_alternative_energy"`
    ObservedReduction *float64 `json:"observed_percent_reduction,omitempty"`
    BootstrapLow *float64 `json:"paired_bootstrap_95pct_low,omitempty"`
    BootstrapHigh *float64 `json:"paired_bootstrap_95pct_high,omitempty"`
    Evidence string `json:"interpretation"`
}
type v3FinalReport struct{
    Version string `json:"version"`
    Source string `json:"source"`
    Limitations string `json:"limitations"`
    Blocks int `json:"randomized_matched_blocks"`
    Seed int64 `json:"order_seed"`
    Static plan `json:"strongest_static_plan"`
    Profiles []profileModel `json:"trained_profiles,omitempty"`
    Summaries []v3ArmSummary `json:"arms"`
    Contrasts []v3Contrast `json:"comparisons"`
    Observations []v3Observation `json:"observations,omitempty"`
}

// Ratio-of-sums reduction rather than averaging percentages with different
// energy denominators. Resample full matched blocks to preserve pairing.
func pairedReduction(pairs []v3Pair)(float64,error){
    var a,b float64
    if len(pairs)==0{return 0,errors.New("no pairs")}
    for _,p:=range pairs{
        if !isFinite(p.Base)||!isFinite(p.Alternative)||p.Base<=0||p.Alternative<=0{return 0,errors.New("invalid pair")}
        a+=p.Base;b+=p.Alternative
    }
    return 100*(1-b/a),nil
}
func pairedBootstrap(pairs []v3Pair,seed int64)(float64,float64,error){
    if _,err:=pairedReduction(pairs);err!=nil{return 0,0,err}
    const n=10000
    rng:=rand.New(rand.NewSource(seed))
    values:=make([]float64,n)
    resample:=make([]v3Pair,len(pairs))
    for i:=range values{
        for j:=range resample{resample[j]=pairs[rng.Intn(len(pairs))]}
        v,err:=pairedReduction(resample);if err!=nil{return 0,0,err}
        values[i]=v
    }
    sort.Float64s(values)
    return values[int(float64(n)*.025)],values[int(float64(n)*.975)-1],nil
}
func sameWavePlans(a,b []plan)bool{
    if len(a)!=len(b){return false}
    for i:=range a{if a[i]!=b[i]{return false}}
    return true
}
func v3Compare(byBlock map[int]map[string]v3Observation,base,alt string) v3Contrast{
    c:=v3Contrast{Baseline:base,Alternative:alt,RequiredBlocks:evalBlocks}
    var pairs []v3Pair
    for block:=1;block<=evalBlocks;block++{
        a,okA:=byBlock[block][base];b,okB:=byBlock[block][alt]
        if !okA||!okB{continue}
        if !sameWavePlans(a.Plans,b.Plans){c.DifferentPolicyBlocks++}
        if a.Misses!=0||b.Misses!=0||!a.Energy.Valid||!b.Energy.Valid||a.Energy.EstimatedCPUWh==nil||b.Energy.EstimatedCPUWh==nil||
            *a.Energy.EstimatedCPUWh<=0||*b.Energy.EstimatedCPUWh<=0{continue}
        p:=v3Pair{*a.Energy.EstimatedCPUWh,*b.Energy.EstimatedCPUWh}
        if p.Alternative<p.Base{c.Wins++}
        pairs=append(pairs,p)
    }
    c.MatchedBlocks=len(pairs)
    if len(pairs)!=evalBlocks{
        c.Evidence="Incomplete matched power samples or missed deadlines: no savings estimate. Inspect raw observations and repeat the full experiment."
        return c
    }
    value,err:=pairedReduction(pairs);if err!=nil{c.Evidence=err.Error();return c}
    c.ObservedReduction=&value
    low,high,err:=pairedBootstrap(pairs,37105);if err!=nil{c.Evidence=err.Error();return c}
    c.BootstrapLow=&low;c.BootstrapHigh=&high
    if c.DifferentPolicyBlocks==0{
        c.Evidence="Identical wave plans: observed differences are repeatability/noise, not a policy benefit."
    }else if low>0{
        c.Evidence="Positive estimated reduction with exploratory paired bootstrap interval above zero in this lab sample. Replicate before claiming a general effect."
    }else if high<0{
        c.Evidence="Estimated CPU energy increased; paired interval below zero in this lab sample."
    }else{
        c.Evidence="Uncertain reduction: paired interval includes zero. No convincing energy advantage established."
    }
    return c
}

func v3Report(args []string)error{
    fs:=flag.NewFlagSet("v3-report",flag.ContinueOnError)
    input:=fs.String("evaluation","v3-evaluation.json","held-out block trials")
    raw:=fs.String("log","v3-eval-power.txt","host power log")
    compact:=fs.Bool("summary",false,"omit individual observations and training profiles")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    var f v3RunFile
    if err:=readJSON(*input,&f);err!=nil{return err}
    if f.Version!=v3Version||f.Phase!="evaluation"||len(f.Records)!=evalBlocks*len(v3Arms)||f.Model==nil{
        return errors.New("incomplete evaluation; wait for all 30 runs")
    }
    if err:=v3ValidateModel(*f.Model);err!=nil{return err}
    if f.Static!=f.Model.StrongestStatic{return errors.New("static comparator differs from trained model")}
    samples,err:=openPower(*raw);if err!=nil{return err}
    out:=v3FinalReport{Version:v3Version,Source:"macOS estimated CPU subsystem energy integrated over matched Docker trace observation windows",Limitations:"Host CPU subsystem, not wall electricity or attributed container energy. Ten randomized blocks, five repeated trace shapes, two training observations per configuration. Bootstrap intervals are exploratory, not guarantees or formal proof. Background tasks, idle power and timestamp sampling affect results. No water or cooling measurements.",Blocks:evalBlocks,Seed:f.Seed,Static:f.Static,Profiles:f.Model.Profiles}
    arms:=map[string]*v3ArmSummary{}
    totals:=map[string]float64{}
    bmap:=map[int]map[string]v3Observation{}
    hashes:=map[int]string{}
    for _,role:=range v3Arms{arms[role]=&v3ArmSummary{Role:role}}
    lastEnd:=time.Time{}
    for _,record:=range f.Records{
        r:=record.Run
        spec,err:=v3MixedTrace(record.Block);if err!=nil{return err}
        if err=v3ValidateRun(r,spec);err!=nil{return err}
        if !lastEnd.IsZero()&&r.Trial.Start.Before(lastEnd){return errors.New("overlapping or out-of-order evaluation intervals")}
        lastEnd=r.Trial.End
        a:=arms[r.Role];if a==nil{return errors.New("unknown arm")}
        if (r.Role=="fixed"&&r.Plan!=fixedPlan)||(r.Role=="strongest_static"&&r.Plan!=f.Static){return errors.New("static configuration changed")}
        if hashes[record.Block]!=""&&hashes[record.Block]!=r.Trial.Checksum{return errors.New("mismatched workload results")}
        hashes[record.Block]=r.Trial.Checksum
        if bmap[record.Block]==nil{bmap[record.Block]=map[string]v3Observation{}}
        if _,exists:=bmap[record.Block][r.Role];exists{return errors.New("duplicate block arm")}
        e:=estimate(samples,evaluation{r.Role,r.Trial})
        v:=v3Observation{Block:record.Block,Role:r.Role,Energy:e,Misses:r.Missed,Requests:r.Requests}
        for _,w:=range r.Waves{
            v.Plans=append(v.Plans,w.Plan)
            v.WorstLatency=math.Max(v.WorstLatency,w.MaxLatencySeconds)
        }
        bmap[record.Block][r.Role]=v
        out.Observations=append(out.Observations,v)
        a.Runs++;a.CompletedJobs+=r.Trial.Jobs;a.Misses+=r.Missed;a.MeanRequests+=float64(r.Requests)
        a.WorstLatency=math.Max(a.WorstLatency,v.WorstLatency)
        if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{a.ValidPowerRuns++;totals[r.Role]+=*e.EstimatedCPUWh}
    }
    for i:=1;i<=evalBlocks;i++{if len(bmap[i])!=len(v3Arms){return fmt.Errorf("missing arm in block %d",i)}}
    for _,role:=range v3Arms{
        a:=arms[role]
        if a.Runs!=evalBlocks{return errors.New("unbalanced arms")}
        a.MeanRequests/=float64(a.Runs)
        if a.ValidPowerRuns==evalBlocks{v:=totals[role]/float64(a.Runs);a.MeanWh=&v}
        out.Summaries=append(out.Summaries,*a)
    }
    out.Contrasts=[]v3Contrast{
        v3Compare(bmap,"fixed","strongest_static"),
        v3Compare(bmap,"fixed","adaptive"),
        v3Compare(bmap,"strongest_static","adaptive"),
    }
    if *compact {out.Observations=nil;out.Profiles=nil}
    return printJSON(out)
}
