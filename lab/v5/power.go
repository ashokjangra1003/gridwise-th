package main

import (
    "bufio"
    "errors"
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


func openPower(path string)([]powerSample,error){
    f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
    return parsePower(f,time.Local)
}
