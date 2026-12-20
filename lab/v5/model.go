package main

import (
    "context"
    "encoding/json"
    "errors"
    "flag"
    "fmt"
    "io"
    "math/rand"
    "os"
    "time"
)

var profiles=[]string{"short","long"}
var roles=[]string{"baseline","tuned_aggregate","tuned_rollup","adaptive"}
type candidate struct {
    Config configuration `json:"configuration"`
    Runs int `json:"training_runs"`
    Valid int `json:"valid_power_runs"`
    Misses int `json:"deadline_misses"`
    MeanWh float64 `json:"mean_estimated_cpu_wh"`
    MeanWait float64 `json:"mean_pool_wait_seconds"`
    Eligible bool `json:"eligible"`
}
type profileModel struct {
    Class string `json:"report_window"`
    Candidates []candidate `json:"candidates"`
    Preferred configuration `json:"preferred"`
    Reason string `json:"reason"`
}
type model struct {
    Version string `json:"version"`
    Method string `json:"method"`
    Profiles []profileModel `json:"profiles"`
    BestAggregate configuration `json:"best_static_aggregate"`
    BestRollup configuration `json:"best_static_rollup"`
}
func choose(cs []candidate)(configuration,string){
    if len(cs)!=len(candidates)||!cs[2].Eligible{return baseline,"Baseline training failed eligibility; conservative fallback."}
    best:=cs[2]
    for _,c:=range cs{if c.Eligible&&c.MeanWh<best.MeanWh{best=c}}
    if best.Config!=baseline&&best.MeanWh<=.98*cs[2].MeanWh{return best.Config,"Lowest eligible measured training energy, at least 2% below baseline."}
    return baseline,"No eligible configuration improves training energy by at least 2%."
}
func bestStatic(ps []profileModel,strategy string)configuration{
    best:=configuration{strategy,8};bestCost:=0.0;found:=false
    // Test pool 8 first to prefer it on an exact tie.
    for _,pool:=range []int{8,4,2}{
        cfg:=configuration{strategy,pool}
        cost:=0.0;valid:=len(ps)==2
        for _,p:=range ps{
            ok:=false
            for _,c:=range p.Candidates{if c.Config==cfg&&c.Eligible{cost+=c.MeanWh;ok=true}}
            valid=valid&&ok
        }
        if valid&&(!found||cost<bestCost){best=cfg;bestCost=cost;found=true}
    }
    return best
}
func validateModel(m *model)error{
    if m==nil||m.Version!=version||len(m.Profiles)!=2{return errors.New("invalid model")}
    for i,p:=range m.Profiles{
        if p.Class!=profiles[i]||len(p.Candidates)!=6{return errors.New("invalid profiles")}
        for j,c:=range p.Candidates{
            if c.Config!=candidates[j]||c.Runs!=repeats||c.Valid<0||c.Valid>repeats||c.Misses<0||
                !finite(c.MeanWh)||!finite(c.MeanWait)||c.MeanWh<0||c.MeanWait<0||
                c.Eligible!=(c.Valid==repeats&&c.Misses==0&&c.MeanWh>0){return errors.New("invalid calibration candidate")}
        }
        want,_:=choose(p.Candidates);if p.Preferred!=want{return errors.New("inconsistent model preference")}
    }
    if m.BestAggregate!=bestStatic(m.Profiles,"aggregate")||m.BestRollup!=bestStatic(m.Profiles,"rollup"){return errors.New("inconsistent static choices")}
    return nil
}
func policyForRole(m *model,role string)map[string]configuration{
    switch role{
    case "baseline":return fixedPolicy(baseline)
    case "tuned_aggregate":return fixedPolicy(m.BestAggregate)
    case "tuned_rollup":return fixedPolicy(m.BestRollup)
    case "adaptive":return map[string]configuration{"short":m.Profiles[0].Preferred,"long":m.Profiles[1].Preferred}
    }
    return nil
}
func readJSON(r io.Reader,v any)error{
    d:=json.NewDecoder(io.LimitReader(r,4*1024*1024))
    if err:=d.Decode(v);err!=nil{return err}
    var extra any;if err:=d.Decode(&extra);err!=io.EOF{return errors.New("unexpected trailing JSON")}
    return nil
}
func readFile(path string,v any)error{f,err:=os.Open(path);if err!=nil{return err};defer f.Close();return readJSON(f,v)}
func progress(label string,i,n int,r record){
    fmt.Fprintf(os.Stderr,"%s %02d/%02d %s %s: %d reports, %d aggregate, %d rollup, %d pool waits, %d late, %.2fs\n",label,i,n,r.Profile,r.Role,r.Trial.Jobs,r.Metrics.Aggregate,r.Metrics.Rollup,r.Metrics.WaitCount,r.Misses,r.Trial.WallSeconds)
}
func calibrate(args []string)error{
    if len(args)!=0{return errors.New("calibrate takes no options")}
    ctx,cancel:=context.WithTimeout(context.Background(),11*time.Minute);defer cancel()
    f:=runFile{Version:version,Phase:"training",Seed:51629}
    rng:=rand.New(rand.NewSource(f.Seed))
    type task struct{profile string;cfg configuration}
    tasks:=[]task{}
    for _,p:=range profiles{for _,cfg:=range candidates{tasks=append(tasks,task{p,cfg})}}
    hashes:=map[string]string{}
    for b:=1;b<=repeats;b++{
        for _,i:=range rng.Perm(len(tasks)){
            t:=tasks[i]
            r,err:=runTrial(ctx,b,t.profile,configKey(t.cfg),fixedPolicy(t.cfg));if err!=nil{return err}
            if h:=hashes[t.profile];h!=""&&h!=r.Trial.Checksum{return errors.New("calibration result mismatch")}
            hashes[t.profile]=r.Trial.Checksum
            f.Records=append(f.Records,r);progress("train",len(f.Records),repeats*len(tasks),r)
            if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
        }
    }
    return printJSON(f)
}
func learn(args []string)error{
    fs:=flag.NewFlagSet("learn",flag.ContinueOnError)
    input:=fs.String("training","training.json","calibration records")
    log:=fs.String("log","power.txt","aligned host power samples")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    var f runFile;if err:=readFile(*input,&f);err!=nil{return err}
    samples,err:=openPower(*log);if err!=nil{return err}
    m,err:=trainModel(f,samples);if err!=nil{return err}
    return printJSON(m)
}
func trainModel(f runFile,samples []powerSample)(model,error){
    m:=model{Version:version,Method:"One empirical contextual energy model: two report windows, six SQL/pool configurations. Mean matched training CPU Wh, with deadline eligibility and baseline margin. Offline; no neural network."}
    if f.Version!=version||f.Phase!="training"||len(f.Records)!=24{return m,errors.New("incomplete calibration")}
    seen:=map[string]bool{};hashes:=map[string]string{}
    for i,r:=range f.Records{
        if err:=validateRecord(r);err!=nil{return m,err}
        cfg,ok:=configByKey(r.Role);if !ok||!validClass(r.Profile)||r.Block<1||r.Block>repeats{return m,errors.New("invalid training record")}
        if i>0&&r.Trial.Start.Before(f.Records[i-1].Trial.End){return m,errors.New("overlapping training records")}
        k:=fmt.Sprintf("%d/%s/%s",r.Block,r.Profile,r.Role);if seen[k]{return m,errors.New("duplicate training condition")};seen[k]=true
        for _,w:=range r.Waves{if w.Config!=cfg{return m,errors.New("training configuration mismatch")}}
        if h:=hashes[r.Profile];h!=""&&h!=r.Trial.Checksum{return m,errors.New("training checksum mismatch")};hashes[r.Profile]=r.Trial.Checksum
    }
    for _,class:=range profiles{
        p:=profileModel{Class:class}
        for _,cfg:=range candidates{
            c:=candidate{Config:cfg}
            for _,r:=range f.Records{
                if r.Profile!=class||r.Role!=configKey(cfg){continue}
                c.Runs++;c.Misses+=r.Misses;c.MeanWait+=r.Metrics.WaitSeconds
                e:=estimate(samples,evaluation{r.Role,r.Trial})
                if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{c.Valid++;c.MeanWh+=*e.EstimatedCPUWh}
            }
            if c.Runs!=repeats{return m,errors.New("missing calibration condition")}
            c.MeanWait/=float64(c.Runs)
            if c.Valid>0{c.MeanWh/=float64(c.Valid)}
            c.Eligible=c.Valid==repeats&&c.Misses==0&&c.MeanWh>0
            p.Candidates=append(p.Candidates,c)
        }
        p.Preferred,p.Reason=choose(p.Candidates);m.Profiles=append(m.Profiles,p)
    }
    m.BestAggregate=bestStatic(m.Profiles,"aggregate");m.BestRollup=bestStatic(m.Profiles,"rollup")
    return m,validateModel(&m)
}
func evaluate(args []string)error{
    if len(args)!=0{return errors.New("evaluate expects model JSON on stdin")}
    var m model;if err:=readJSON(os.Stdin,&m);err!=nil{return err};if err:=validateModel(&m);err!=nil{return err}
    ctx,cancel:=context.WithTimeout(context.Background(),17*time.Minute);defer cancel()
    f:=runFile{Version:version,Phase:"evaluation",Seed:50417,Model:&m}
    rng:=rand.New(rand.NewSource(f.Seed))
    for b:=1;b<=blockCount;b++{
        checksum:=""
        for _,i:=range rng.Perm(len(roles)){
            role:=roles[i];r,err:=runTrial(ctx,b,"mixed",role,policyForRole(&m,role));if err!=nil{return err}
            if checksum!=""&&checksum!=r.Trial.Checksum{return errors.New("matched results differ")}
            checksum=r.Trial.Checksum;f.Records=append(f.Records,r);progress("eval",len(f.Records),blockCount*len(roles),r)
            if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
        }
    }
    return printJSON(f)
}
