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
type observation struct {
    Block int `json:"block"`
    Role string `json:"role"`
    Energy powerEstimate `json:"energy"`
    Metrics counters `json:"metrics"`
    Misses int `json:"misses"`
    Modes []string `json:"wave_configurations"`
    P95 float64 `json:"p95_seconds"`
}
type armSummary struct {
    Role string `json:"role"`
    Runs int `json:"runs"`
    Valid int `json:"valid_power_runs"`
    Completed int `json:"completed_api_responses"`
    Misses int `json:"deadline_misses"`
    Queries int64 `json:"total_database_summary_queries"`
    Aggregate int64 `json:"aggregate_queries"`
    Rollup int64 `json:"rollup_queries"`
    Waits int64 `json:"pool_wait_count"`
    WaitSeconds float64 `json:"pool_wait_seconds"`
    Changes int64 `json:"pool_changes"`
    MeanWh *float64 `json:"mean_estimated_cpu_wh_per_trace,omitempty"`
    WhPerRequest *float64 `json:"estimated_cpu_wh_per_response,omitempty"`
    WorstRunP95 float64 `json:"worst_run_p95_seconds"`
}
type contrast struct {
    Base string `json:"baseline"`
    Alternative string `json:"alternative"`
    Matched int `json:"valid_matched_blocks"`
    Different int `json:"distinct_policy_blocks"`
    Wins int `json:"blocks_with_lower_alternative_energy"`
    Reduction *float64 `json:"observed_energy_reduction_percent,omitempty"`
    Low *float64 `json:"paired_bootstrap_95pct_low,omitempty"`
    High *float64 `json:"paired_bootstrap_95pct_high,omitempty"`
    Interpretation string `json:"interpretation"`
}
type reportOutput struct {
    Version string `json:"version"`
    Source string `json:"energy_source"`
    Limitations string `json:"limitations"`
    BestAggregate configuration `json:"best_static_aggregate"`
    BestRollup configuration `json:"best_static_rollup"`
    Guardrail string `json:"deployment_recommendation"`
    Profiles []profileModel `json:"training_profiles,omitempty"`
    Arms []armSummary `json:"arms"`
    Comparisons []contrast `json:"comparisons"`
    Observations []observation `json:"observations,omitempty"`
}
type pair struct{Base,Alt float64}
func reduction(p []pair)(float64,error){
    if len(p)==0{return 0,errors.New("no matched pairs")}
    var a,b float64
    for _,x:=range p{
        if !finite(x.Base)||!finite(x.Alt)||x.Base<=0||x.Alt<=0{return 0,errors.New("invalid energy")}
        a+=x.Base;b+=x.Alt
    }
    return 100*(1-b/a),nil
}
func bootstrap(p []pair)(float64,float64,error){
    if _,err:=reduction(p);err!=nil{return 0,0,err}
    rng:=rand.New(rand.NewSource(41103));values:=make([]float64,10000);sample:=make([]pair,len(p))
    for i:=range values{
        for j:=range sample{sample[j]=p[rng.Intn(len(p))]}
        v,err:=reduction(sample);if err!=nil{return 0,0,err};values[i]=v
    }
    sort.Float64s(values);return values[250],values[9749],nil
}
func same(a,b []string)bool{
    if len(a)!=len(b){return false}
    for i:=range a{if a[i]!=b[i]{return false}}
    return true
}
func compare(byBlock map[int]map[string]observation,base,alt string)contrast{
    c:=contrast{Base:base,Alternative:alt}
    var pairs []pair
    for i:=1;i<=blockCount;i++{
        a,okA:=byBlock[i][base];b,okB:=byBlock[i][alt]
        if !okA||!okB{continue}
        if !same(a.Modes,b.Modes){c.Different++}
        if a.Misses!=0||b.Misses!=0||!a.Energy.Valid||!b.Energy.Valid||a.Energy.EstimatedCPUWh==nil||b.Energy.EstimatedCPUWh==nil||
            *a.Energy.EstimatedCPUWh<=0||*b.Energy.EstimatedCPUWh<=0{continue}
        p:=pair{*a.Energy.EstimatedCPUWh,*b.Energy.EstimatedCPUWh}
        if p.Alt<p.Base{c.Wins++};pairs=append(pairs,p)
    }
    c.Matched=len(pairs)
    if c.Matched!=blockCount{c.Interpretation="Incomplete or deadline-violating pairs; no energy saving established.";return c}
    v,err:=reduction(pairs);if err!=nil{c.Interpretation=err.Error();return c}
    lo,hi,err:=bootstrap(pairs);if err!=nil{c.Interpretation=err.Error();return c}
    c.Reduction=&v;c.Low=&lo;c.High=&hi
    if c.Different==0{c.Interpretation="Identical policies: differences are repeatability/noise, not policy savings."}else if lo>0{
        c.Interpretation="Estimated energy decreased in this matched lab sample; replicate before claiming a general effect."
    }else if hi<0{c.Interpretation="Estimated energy increased; exploratory interval below zero."}else{
        c.Interpretation="Interval includes zero; no convincing energy advantage established."
    }
    return c
}
func favorable(c contrast)bool{return c.Matched==blockCount&&c.Different>0&&c.Low!=nil&&*c.Low>0}
func report(args []string)error{
    fs:=flag.NewFlagSet("report",flag.ContinueOnError)
    input:=fs.String("evaluation","evaluation.json","held-out records")
    log:=fs.String("log","power.txt","host power samples")
    compact:=fs.Bool("summary",false,"omit observations")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    var f runFile
    if err:=readFile(*input,&f);err!=nil{return err}
    if f.Version!=version||f.Phase!="evaluation"||len(f.Records)!=blockCount*len(roles){return errors.New("incomplete evaluation")}
    if err:=validateModel(f.Model);err!=nil{return err}
    samples,err:=openPower(*log);if err!=nil{return err}
    out:=reportOutput{Version:version,Source:"Mac host CPU subsystem estimates integrated over identical timed Docker API report traces.",
        Limitations:"Host CPU energy, not wall electricity or exact container attribution. Synthetic frozen sales fixture; rollup build/refresh energy excluded from read traces and must be assessed separately. Randomized ten matched blocks with five repeated shapes; exploratory bootstrap intervals, two calibration observations per condition, multiple comparisons not adjusted. No water or cooling measurement. Model receives report window at request time.",BestAggregate:f.Model.BestAggregate,BestRollup:f.Model.BestRollup,Profiles:f.Model.Profiles}
    arms:=map[string]*armSummary{};totals:=map[string]float64{}
    blocks:=map[int]map[string]observation{};hashes:=map[int]string{}
    for _,r:=range roles{arms[r]=&armSummary{Role:r}}
    lastEnd:=time.Time{}
    for _,r:=range f.Records{
        if err=validateRecord(r);err!=nil{return err}
        if r.Profile!="mixed"||r.Block<1||r.Block>blockCount||arms[r.Role]==nil{return errors.New("invalid evaluation arm")}
        if !lastEnd.IsZero()&&r.Trial.Start.Before(lastEnd){return errors.New("overlapping evaluation windows")};lastEnd=r.Trial.End
        if hashes[r.Block]!=""&&hashes[r.Block]!=r.Trial.Checksum{return errors.New("response checksums differ")};hashes[r.Block]=r.Trial.Checksum
        if blocks[r.Block]==nil{blocks[r.Block]=map[string]observation{}}
        if _,ok:=blocks[r.Block][r.Role];ok{return errors.New("duplicate arm")}
        p:=policyForRole(f.Model,r.Role)
        e:=estimate(samples,evaluation{r.Role,r.Trial})
        v:=observation{Block:r.Block,Role:r.Role,Energy:e,Metrics:r.Metrics,Misses:r.Misses,P95:r.P95}
        for _,w:=range r.Waves{
            if w.Config!=p[w.Class]{return errors.New("wave configuration differs from model")}
            v.Modes=append(v.Modes,configKey(w.Config))
        }
        blocks[r.Block][r.Role]=v;out.Observations=append(out.Observations,v)
        a:=arms[r.Role];a.Runs++;a.Completed+=r.Trial.Jobs;a.Misses+=r.Misses
        a.Queries+=r.Metrics.DBQueries;a.Aggregate+=r.Metrics.Aggregate;a.Rollup+=r.Metrics.Rollup
        a.Waits+=r.Metrics.WaitCount;a.WaitSeconds+=r.Metrics.WaitSeconds;a.Changes+=r.Metrics.PoolChanges
        a.WorstRunP95=math.Max(a.WorstRunP95,r.P95)
        if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{a.Valid++;totals[r.Role]+=*e.EstimatedCPUWh}
    }
    for i:=1;i<=blockCount;i++{if len(blocks[i])!=len(roles){return fmt.Errorf("missing arm in block %d",i)}}
    for _,role:=range roles{
        a:=arms[role];if a.Runs!=blockCount{return errors.New("unbalanced evaluation")}
        if a.Valid==blockCount{
            v:=totals[role]/float64(a.Runs);u:=totals[role]/float64(a.Completed);a.MeanWh=&v;a.WhPerRequest=&u
        }
        out.Arms=append(out.Arms,*a)
    }
    ba:=compare(blocks,"baseline","tuned_aggregate")
    br:=compare(blocks,"baseline","tuned_rollup")
    ar:=compare(blocks,"tuned_aggregate","tuned_rollup")
    bi:=compare(blocks,"baseline","adaptive")
    ai:=compare(blocks,"tuned_aggregate","adaptive")
    ri:=compare(blocks,"tuned_rollup","adaptive")
    out.Comparisons=[]contrast{ba,br,ar,bi,ai,ri}
    out.Guardrail="Retain baseline pending convincing evidence of a distinct policy advantage."
    if favorable(ba){out.Guardrail="Tuned aggregate is a candidate for replication; it reduced estimated CPU energy without requiring rollups."}
    if favorable(br)&&favorable(ar){out.Guardrail="Static rollup is a candidate for read-phase replication; verify refresh cost, storage and data freshness before claiming net savings."}
    if favorable(bi)&&favorable(ai)&&favorable(ri){out.Guardrail="Adaptive policy is a candidate for replication; it beat all fixed arms on estimated read-phase CPU energy. Account for any rollup maintenance cost and freshness."}
    if *compact{out.Observations=nil;out.Profiles=nil}
    return printJSON(out)
}
