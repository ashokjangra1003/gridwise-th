package main

import (
    "bufio"
    "encoding/json"
    "errors"
    "flag"
    "fmt"
    "io"
    "os"
    "regexp"
    "sort"
    "strconv"
    "strings"
    "time"
)

type powerSample struct {
    End time.Time
    Duration time.Duration
    Milliwatts float64
}

var sampleHeader = regexp.MustCompile(`Sampled system activity \(([^)]+)\)\s*\(([0-9.]+)\s*ms elapsed\)`)
var cpuPowerLine = regexp.MustCompile(`^\s*CPU Power:\s*([0-9.]+)\s*mW\s*$`)

func parseSampleTime(s string, location *time.Location) (time.Time,error) {
    // Collapse duplicate spaces used by ctime for single-digit days.
    s = strings.Join(strings.Fields(s)," ")
    for _,layout:=range []string{
        "Mon Jan 2 15:04:05 2006 -0700",
        "Mon Jan 2 15:04:05 -0700 2006",
        "Mon Jan 2 15:04:05 2006 MST",
        "Mon Jan 2 15:04:05 2006",
        time.RFC3339Nano,
    } {
        if t,err:=time.ParseInLocation(layout,s,location);err==nil { return t,nil }
    }
    return time.Time{},fmt.Errorf("unsupported powermetrics time %q",s)
}

func parsePower(r io.Reader, location *time.Location) ([]powerSample,error) {
    scanner:=bufio.NewScanner(r)
    scanner.Buffer(make([]byte,64*1024),1024*1024)
    var samples []powerSample
    var current powerSample
    validHeader,seenPower:=false,false
    flush:=func(){
        if validHeader && seenPower {samples=append(samples,current)}
    }
    for scanner.Scan() {
        line:=scanner.Text()
        if strings.Contains(line,"Sampled system activity") {
            flush()
            validHeader,seenPower=false,false
            header:=sampleHeader.FindStringSubmatch(line)
            if len(header)!=3 {continue}
            stamp,err:=parseSampleTime(header[1],location)
            if err!=nil {return nil,err}
            ms,err:=strconv.ParseFloat(header[2],64)
            if err!=nil || ms<=0 || ms>10000 {continue}
            current=powerSample{End:stamp,Duration:time.Duration(ms*float64(time.Millisecond))}
            validHeader=true
        } else if validHeader && !seenPower {
            match:=cpuPowerLine.FindStringSubmatch(line)
            if len(match)==2 {
                mw,err:=strconv.ParseFloat(match[1],64)
                if err==nil && mw>=0 && mw<1000000 {
                    current.Milliwatts=mw
                    seenPower=true
                }
            }
        }
    }
    if err:=scanner.Err();err!=nil {return nil,err}
    flush()
    if len(samples)==0 {
        return nil,errors.New("no supported CPU Power (mW) samples; inspect your Mac's powermetrics output")
    }
    sort.SliceStable(samples,func(i,j int)bool{return samples[i].End.Before(samples[j].End)})
    return samples,nil
}

type powerEstimate struct {
    Role string `json:"role"`
    Workers int `json:"workers"`
    Jobs int `json:"jobs"`
    Start time.Time `json:"start_utc"`
    End time.Time `json:"end_utc"`
    Samples int `json:"overlapping_samples"`
    Coverage float64 `json:"time_coverage_fraction"`
    CoveredSeconds float64 `json:"covered_seconds"`
    CoveredCPUWh float64 `json:"covered_cpu_wh"`
    EstimatedCPUWh *float64 `json:"estimated_full_trial_cpu_wh,omitempty"`
    MeanCPUWatts *float64 `json:"mean_cpu_watts,omitempty"`
    Valid bool `json:"adequate_sampling"`
}

func estimate(samples []powerSample, e evaluation) powerEstimate {
    t:=e.Trial
    p:=powerEstimate{Role:e.Role,Workers:t.Workers,Jobs:t.Jobs,Start:t.Start,End:t.End}
    last:=t.Start
    for _,s:=range samples {
        start:=s.End.Add(-s.Duration)
        end:=s.End
        if start.Before(last) {start=last}
        if end.After(t.End) {end=t.End}
        if !end.After(start) {continue}
        // Time-weighted intersection. Each sample is an estimated average.
        dt:=end.Sub(start).Seconds()
        p.CoveredSeconds+=dt
        p.CoveredCPUWh+=(s.Milliwatts/1000)*dt/3600
        p.Samples++
        last=end
    }
    duration:=t.End.Sub(t.Start).Seconds()
    if duration>0 {p.Coverage=p.CoveredSeconds/duration}
    p.Valid=duration>=5 && p.Samples>=5 && p.Coverage>=0.90 && p.CoveredSeconds>0
    if p.Valid {
        mean:=p.CoveredCPUWh*3600/p.CoveredSeconds
        estimated:=mean*duration/3600
        p.MeanCPUWatts=&mean
        p.EstimatedCPUWh=&estimated
    }
    return p
}

type powerReport struct {
    Source string `json:"source"`
    Limitations string `json:"limitations"`
    Trials []powerEstimate `json:"trials"`
    BaselineMeanCPUWh *float64 `json:"baseline_mean_estimated_cpu_wh,omitempty"`
    SelectedMeanCPUWh *float64 `json:"selected_mean_estimated_cpu_wh,omitempty"`
    CPUWhReductionPercent *float64 `json:"estimated_cpu_energy_reduction_percent,omitempty"`
    SelectedWorkers int `json:"selected_workers"`
    DifferentConfiguration bool `json:"different_configuration"`
    Note string `json:"note"`
    PowerTraining []powerEstimate `json:"power_model_training,omitempty"`
    PowerModels []energyModel `json:"power_model_predictions,omitempty"`
    LearnedPowerWorkers *int `json:"learned_power_workers,omitempty"`
    PowerTrainingNote string `json:"power_training_note,omitempty"`
}

func readJSON(path string,target any)error {
    f,err:=os.Open(path)
    if err!=nil {return err}
    defer f.Close()
    return json.NewDecoder(io.LimitReader(f,4*1024*1024)).Decode(target)
}

func powerCommand(args []string)error {
    fs:=flag.NewFlagSet("power",flag.ContinueOnError)
    file:=fs.String("log","powermetrics.txt","host powermetrics text file")
    benchmarkFile:=fs.String("benchmark","","JSON benchmark report")
    baseline:=fs.String("baseline","","baseline run JSON")
    selected:=fs.String("selected","","selected run JSON")
    if err:=fs.Parse(args);err!=nil{return err}
    if fs.NArg()!=0{return errors.New("invalid arguments")}
    var ev []evaluation
    var selectedWorkers int
    var training []trial
    slowdown:=1.25
    if *benchmarkFile!="" && *baseline=="" && *selected=="" {
        var r benchmarkReport
        if err:=readJSON(*benchmarkFile,&r);err!=nil{return err}
        ev=r.Evaluation
        selectedWorkers=r.SelectedWorkers
        training=r.Training
        slowdown=r.MaxSlowdown
    } else if *benchmarkFile=="" && *baseline!="" && *selected!="" {
        var a,b trial
        if err:=readJSON(*baseline,&a);err!=nil{return err}
        if err:=readJSON(*selected,&b);err!=nil{return err}
        ev=[]evaluation{{"baseline",a},{"selected",b}}
        selectedWorkers=b.Workers
    } else {
        return errors.New("supply -benchmark OR both -baseline and -selected")
    }
    if len(ev)<2 || len(ev)>6 || selectedWorkers<1 || selectedWorkers>3 {
        return errors.New("invalid evaluation runs")
    }
    reference:=ev[0].Trial
    if reference.Checksum=="" || !validWork(reference.Jobs,reference.Rounds) {
        return errors.New("invalid workload metadata")
    }
    for _,e:=range ev {
        t:=e.Trial
        if t.Checksum!=reference.Checksum || t.Jobs!=reference.Jobs || t.Rounds!=reference.Rounds ||
            !t.End.After(t.Start) || t.End.Sub(t.Start)>runTimeout+time.Second ||
            (e.Role=="baseline" && t.Workers!=3) ||
            (e.Role=="selected" && t.Workers!=selectedWorkers) ||
            (e.Role!="baseline" && e.Role!="selected") {
            return errors.New("comparison requires identical completed workloads and valid test intervals")
        }
    }
    f,err:=os.Open(*file)
    if err!=nil{return err}
    defer f.Close()
    samples,err:=parsePower(f,time.Local)
    if err!=nil{return err}
    report:=powerReport{
        Source:"macOS powermetrics CPU subsystem power estimates (mW), integrated over benchmark wall time",
        Limitations:"host-wide CPU subsystem, not container attribution or wall electricity; timestamp rounding and partial samples introduce uncertainty; uncovered time extrapolated only at >=90% coverage; background tasks affect results",
        SelectedWorkers:selectedWorkers,DifferentConfiguration:selectedWorkers!=3,
    }
    var a,b float64
    var na,nb int
    allValid:=true
    for _,e:=range ev {
        p:=estimate(samples,e)
        report.Trials=append(report.Trials,p)
        if !p.Valid {allValid=false;continue}
        if e.Role=="baseline" {a+=*p.EstimatedCPUWh;na++} else {b+=*p.EstimatedCPUWh;nb++}
    }
    if allValid && na==nb && na>0 && a>0 {
        a/=float64(na)
        b/=float64(nb)
        reduction:=100*(1-b/a)
        report.BaselineMeanCPUWh=&a
        report.SelectedMeanCPUWh=&b
        report.CPUWhReductionPercent=&reduction
        report.Note="Compare latency and repeated trials before drawing conclusions. Negative reduction means more estimated energy. This is not measured AC electricity."
        if selectedWorkers==3 {
            report.Note="Same worker count: differences are repeatability/noise, not optimization savings."
        }
    } else {
        report.Note="Insufficient aligned CPU power samples or balanced runs. No savings calculation. Try a longer identical bounded job batch, or an external AC energy meter."
    }
    // Separately learn from the power samples of the training trials, never
    // from held-out outcomes. A new evaluation must use this recommendation.
    if len(training)>0 {
        models:=make([]energyModel,3)
        for i:=range models {models[i].Workers=i+1}
        complete:=true
        for _,t:=range training {
            if t.Workers<1||t.Workers>3||t.Checksum!=reference.Checksum||t.Jobs!=reference.Jobs||
                t.Rounds!=reference.Rounds||!t.End.After(t.Start) {complete=false;continue}
            p:=estimate(samples,evaluation{"power_training",t})
            report.PowerTraining=append(report.PowerTraining,p)
            if !p.Valid {complete=false;continue}
            m:=&models[t.Workers-1]
            m.Samples++
            m.MeanCPUWh+=*p.EstimatedCPUWh
            m.MeanWallSeconds+=t.WallSeconds
        }
        for i:=range models {
            m:=&models[i]
            if m.Samples<2 {complete=false}
            if m.Samples>0 {
                m.MeanCPUWh/=float64(m.Samples)
                m.MeanWallSeconds/=float64(m.Samples)
            }
        }
        report.PowerModels=models
        choice,ok:=choosePower(models,slowdown,complete)
        if ok {
            report.LearnedPowerWorkers=&choice
            report.PowerTrainingNote="Energy-aware recommendation from training samples only. Run NEW matched baseline/selected trials to validate this choice; held-out CPU-proxy evaluation above may use another worker count."
        } else {
            report.PowerTrainingNote="Insufficient repeated, aligned training samples for a power-based recommendation; no recommendation inferred from missing data."
        }
    }
    return printJSON(report)
}

type energyModel struct {
    Workers int `json:"workers"`
    Samples int `json:"training_samples"`
    MeanCPUWh float64 `json:"predicted_host_cpu_wh"`
    MeanWallSeconds float64 `json:"predicted_wall_seconds"`
}

func choosePower(models []energyModel, slowdown float64, complete bool) (int,bool) {
    if !complete || len(models)!=3 || !(slowdown>=1 && slowdown<=2) {return 0,false}
    for i,m:=range models {
        if m.Workers!=i+1 || m.Samples<2 || !(m.MeanCPUWh>0) || !(m.MeanWallSeconds>0) {
            return 0,false
        }
    }
    base,best:=models[2],models[2]
    for _,m:=range models[:2] {
        if m.MeanWallSeconds<=base.MeanWallSeconds*slowdown &&
            m.MeanCPUWh<base.MeanCPUWh*0.98 && m.MeanCPUWh<best.MeanCPUWh {best=m}
    }
    return best.Workers,true
}
