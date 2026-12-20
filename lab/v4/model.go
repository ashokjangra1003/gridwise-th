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
var profiles=[]string{"hot","cold"}
var modes=[]string{"direct","cache"}
var roles=[]string{"direct","cache","adaptive"}

type candidate struct {
    Mode string `json:"mode"`
    Runs int `json:"training_runs"`
    Valid int `json:"valid_power_runs"`
    Misses int `json:"deadline_misses"`
    MeanWh float64 `json:"mean_estimated_cpu_wh,omitempty"`
    MeanQueries float64 `json:"mean_database_queries"`
    Eligible bool `json:"eligible"`
}
type profileModel struct {
    Class string `json:"request_pattern"`
    Candidates []candidate `json:"candidates"`
    Preferred string `json:"preferred"`
    Reason string `json:"reason"`
}
type model struct {
    Version string `json:"version"`
    Method string `json:"method"`
    Profiles []profileModel `json:"profiles"`
    Static string `json:"strongest_static_policy"`
    StaticReason string `json:"static_reason"`
}
func readJSON(path string,v any)error{
    f,err:=os.Open(path);if err!=nil{return err};defer f.Close()
    return json.NewDecoder(io.LimitReader(f,4*1024*1024)).Decode(v)
}
func fixedPolicy(mode string)map[string]string{return map[string]string{"hot":mode,"cold":mode}}
func (m model) policy()map[string]string{
    p:=map[string]string{};for _,v:=range m.Profiles{p[v.Class]=v.Preferred};return p
}
func choose(c []candidate)(string,string){
    if len(c)!=2||!c[0].Eligible||!c[1].Eligible{return "direct","Conservative fallback: insufficient deadline-feasible paired training energy."}
    if c[1].MeanWh<c[0].MeanWh*.98{return "cache","Cache used at least 2% less estimated training CPU energy; both met deadlines."}
    return "direct","No >=2% estimated training energy improvement from caching."
}
func staticChoice(p []profileModel)(string,string){
    var a,b float64
    for _,v:=range p{
        if len(v.Candidates)!=2||!v.Candidates[0].Eligible||!v.Candidates[1].Eligible{return "direct","Fallback: incomplete comparative calibration."}
        a+=v.Candidates[0].MeanWh;b+=v.Candidates[1].MeanWh
    }
    if b<a{return "cache","Lower summed measured training energy across equally weighted patterns."}
    return "direct","Lower or equal summed measured training energy across equally weighted patterns."
}
func validateModel(m model)error{
    if m.Version!=version||len(m.Profiles)!=2||!validMode(m.Static){return errors.New("invalid model")}
    for i,p:=range m.Profiles{
        if p.Class!=profiles[i]||len(p.Candidates)!=2||!validMode(p.Preferred){return errors.New("invalid model profile")}
        for j,c:=range p.Candidates{
            if c.Mode!=modes[j]||c.Runs!=repeats||c.Valid<0||c.Valid>c.Runs||c.Misses<0||
                !finite(c.MeanWh)||c.MeanWh<0||!finite(c.MeanQueries)||c.MeanQueries<0||
                c.Eligible!=(c.Valid==repeats&&c.Misses==0&&c.MeanWh>0){return errors.New("invalid candidate")}
        }
        pref,_:=choose(p.Candidates);if p.Preferred!=pref{return errors.New("policy does not match training")}
    }
    static,_:=staticChoice(m.Profiles);if m.Static!=static{return errors.New("invalid fixed comparator")}
    return nil
}
func progress(r record,phase string,index,total int){
    fmt.Fprintf(os.Stderr,"%s %02d/%02d %s %s: %d responses, %d SQL queries, %d cache hits, %d late, %.2fs\n",
        phase,index,total,r.Profile,r.Role,r.Trial.Jobs,r.Metrics.DBQueries,r.Metrics.CacheHits,r.Misses,r.Trial.WallSeconds)
}
func calibrate(args []string)error{
    fs:=flag.NewFlagSet("calibrate",flag.ContinueOnError)
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    ctx,cancel:=context.WithTimeout(context.Background(),4*time.Minute);defer cancel()
    f:=runFile{Version:version,Phase:"calibration",Seed:41101}
    rng:=rand.New(rand.NewSource(f.Seed))
    keys:=map[string]string{}
    total:=repeats*len(profiles)*len(modes)
    for block:=1;block<=repeats;block++{
        for _,i:=range rng.Perm(len(profiles)){
            profile:=profiles[i]
            for _,j:=range rng.Perm(len(modes)){
                mode:=modes[j]
                r,err:=runTrial(ctx,block,profile,mode,fixedPolicy(mode));if err!=nil{return err}
                if keys[profile]!=""&&keys[profile]!=r.Trial.Checksum{return errors.New("calibration checksums differ")}
                keys[profile]=r.Trial.Checksum
                f.Records=append(f.Records,r);progress(r,"training",len(f.Records),total)
                if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
            }
        }
    }
    return printJSON(f)
}
func learn(args []string)error{
    fs:=flag.NewFlagSet("learn",flag.ContinueOnError)
    input:=fs.String("training","training.json","calibration records")
    log:=fs.String("log","power.txt","host power log")
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("unexpected arguments")}
    var f runFile
    if err:=readJSON(*input,&f);err!=nil{return err}
    if f.Version!=version||f.Phase!="calibration"||len(f.Records)!=repeats*len(profiles)*len(modes){return errors.New("incomplete calibration")}
    samples,err:=openPower(*log);if err!=nil{return err}
    rows:=map[string]map[string]*candidate{}
    for _,p:=range profiles{
        rows[p]=map[string]*candidate{};for _,mode:=range modes{rows[p][mode]=&candidate{Mode:mode}}
    }
    keys:=map[string]string{};seen:=map[string]bool{}
    for _,r:=range f.Records{
        if err=validateRecord(r);err!=nil{return err}
        if !validClass(r.Profile)||!validMode(r.Role)||r.Block<1||r.Block>repeats{return errors.New("invalid calibration arm")}
        key:=fmt.Sprintf("%d/%s/%s",r.Block,r.Profile,r.Role)
        if seen[key]{return errors.New("duplicate calibration arm")};seen[key]=true
        if keys[r.Profile]!=""&&keys[r.Profile]!=r.Trial.Checksum{return errors.New("calibration checksums differ")}
        keys[r.Profile]=r.Trial.Checksum
        a:=rows[r.Profile][r.Role];a.Runs++;a.Misses+=r.Misses;a.MeanQueries+=float64(r.Metrics.DBQueries)
        e:=estimate(samples,evaluation{r.Role,r.Trial})
        if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{a.Valid++;a.MeanWh+=*e.EstimatedCPUWh}
    }
    m:=model{Version:version,Method:"Empirical energy predictor by known request-pattern descriptor (repeat-heavy or unique); direct or bounded cache. Offline calibration only, no neural network or forecast of future traffic."}
    for _,class:=range profiles{
        p:=profileModel{Class:class}
        for _,mode:=range modes{
            a:=rows[class][mode];if a.Runs!=repeats{return errors.New("unbalanced calibration")}
            a.MeanQueries/=float64(a.Runs)
            if a.Valid>0{a.MeanWh/=float64(a.Valid)}
            a.Eligible=a.Valid==repeats&&a.Misses==0&&a.MeanWh>0
            p.Candidates=append(p.Candidates,*a)
        }
        p.Preferred,p.Reason=choose(p.Candidates)
        m.Profiles=append(m.Profiles,p)
    }
    m.Static,m.StaticReason=staticChoice(m.Profiles)
    return printJSON(m)
}
func evaluate(args []string)error{
    fs:=flag.NewFlagSet("evaluate",flag.ContinueOnError)
    if err:=fs.Parse(args);err!=nil{return err};if fs.NArg()!=0{return errors.New("model JSON on stdin")}
    var m model
    if err:=json.NewDecoder(io.LimitReader(os.Stdin,4*1024*1024)).Decode(&m);err!=nil{return err}
    if err:=validateModel(m);err!=nil{return err}
    ctx,cancel:=context.WithTimeout(context.Background(),13*time.Minute);defer cancel()
    f:=runFile{Version:version,Phase:"evaluation",Seed:41102,Model:&m}
    rng:=rand.New(rand.NewSource(f.Seed))
    for block:=1;block<=blockCount;block++{
        hash:=""
        for _,i:=range rng.Perm(len(roles)){
            role:=roles[i];p:=fixedPolicy(role)
            if role=="adaptive"{p=m.policy()}
            r,err:=runTrial(ctx,block,"mixed",role,p);if err!=nil{return err}
            if hash!=""&&hash!=r.Trial.Checksum{return errors.New("evaluation checksums differ")}
            hash=r.Trial.Checksum
            f.Records=append(f.Records,r);progress(r,"eval",len(f.Records),blockCount*len(roles))
            if err=waitUntil(ctx,time.Now().Add(2*time.Second));err!=nil{return err}
        }
    }
    return printJSON(f)
}
