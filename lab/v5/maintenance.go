package main
import(
    "errors"
    "flag"
    "os"
    "strings"
    "time"
)
func maintenance(args []string)error{
    fs:=flag.NewFlagSet("maintenance",flag.ContinueOnError)
    interval:=fs.String("interval","refresh-interval.txt","SQL clock timestamps")
    log:=fs.String("log","power.txt","host CPU power log")
    count:=fs.Int("count",12,"refreshes")
    if err:=fs.Parse(args);err!=nil{return err}
    if fs.NArg()!=0||*count!=12{return errors.New("expected fixed 12 refreshes")}
    b,err:=os.ReadFile(*interval);if err!=nil{return err}
    fields:=strings.Fields(string(b));if len(fields)!=2{return errors.New("expected exactly two timestamps")}
    start,err:=time.Parse(time.RFC3339Nano,fields[0]);if err!=nil{return err}
    end,err:=time.Parse(time.RFC3339Nano,fields[1]);if err!=nil{return err}
    if !end.After(start)||end.Sub(start)>130*time.Second{return errors.New("invalid refresh interval")}
    samples,err:=openPower(*log);if err!=nil{return err}
    e:=estimate(samples,evaluation{"rollup_refresh_batch",trial{Jobs:*count,Start:start,End:end}})
    out:=struct{
        Count int `json:"completed_refreshes"`
        Seconds float64 `json:"batch_seconds"`
        Energy powerEstimate `json:"energy"`
        PerRefresh *float64 `json:"estimated_host_cpu_wh_per_refresh,omitempty"`
        Limitations string `json:"limitations"`
    }{Count:*count,Seconds:end.Sub(start).Seconds(),Energy:e,Limitations:"Frozen synthetic fixture, full refresh not incremental updates. Host CPU estimate including orchestration/background; not wall energy. Separate batch from read trials. Requires at least 5 seconds, five samples and 90% coverage. Real refresh cadence and freshness must be measured for net savings."}
    if e.Valid&&e.EstimatedCPUWh!=nil&&*e.EstimatedCPUWh>0{v:=*e.EstimatedCPUWh/float64(*count);out.PerRefresh=&v}
    return printJSON(out)
}
