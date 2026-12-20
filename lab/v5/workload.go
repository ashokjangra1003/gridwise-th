package main

import (
    "context"
    "crypto/sha256"
    "encoding/hex"
    "encoding/json"
    "errors"
    "fmt"
    "io"
    "math"
    "net/http"
    "sort"
    "sync"
    "time"
)

const version="gridwise-query-pool-v5"
const requestsPerWave=64
const waveCount=4
const requestsPerTrial=requestsPerWave*waveCount
const horizon=20*time.Second
const deadline=5*time.Second
const trialTimeout=45*time.Second
const blockCount=10
const repeats=2
const apiBase="http://api:8080"

type trial struct {
    Workers int `json:"client_concurrency"`
    Jobs int `json:"completed_reports"`
    Start time.Time `json:"start_utc"`
    End time.Time `json:"end_utc"`
    WallSeconds float64 `json:"wall_seconds"`
    Checksum string `json:"response_checksum"`
}
type evaluation struct {Role string;Trial trial}
type waveResult struct {
    Class string `json:"report_window"`
    Config configuration `json:"configuration"`
    Requests int `json:"requests"`
    Misses int `json:"deadline_misses"`
    P95 float64 `json:"p95_release_to_completion_seconds"`
    Max float64 `json:"max_release_to_completion_seconds"`
}
type record struct {
    Block int `json:"block"`
    Role string `json:"role"`
    Profile string `json:"profile"`
    Trial trial `json:"trial"`
    Waves []waveResult `json:"waves"`
    Metrics counters `json:"api_metrics"`
    Misses int `json:"deadline_misses"`
    P95 float64 `json:"p95_release_to_completion_seconds"`
}
type runFile struct {
    Version string `json:"version"`
    Phase string `json:"phase"`
    Seed int64 `json:"order_seed"`
    Records []record `json:"records"`
    Model *model `json:"model,omitempty"`
}
func validClass(c string)bool{return c=="short"||c=="long"}
func daysFor(c string)int{if c=="short"{return 7};return 31}
func classesFor(profile string,block int)([]string,error){
    switch profile{
    case "short":return []string{"short","short","short","short"},nil
    case "long":return []string{"long","long","long","long"},nil
    case "mixed":
        if block<1||block>blockCount{return nil,errors.New("invalid block")}
        options:=[][]string{
            {"short","long","short","long"},
            {"long","short","short","short"},
            {"short","long","long","long"},
            {"long","short","long","short"},
            {"short","short","long","short"},
        }
        return options[(block-1)%len(options)],nil
    default:return nil,errors.New("invalid workload profile")
    }
}
func newClient()*http.Client{
    return &http.Client{Timeout:6*time.Second,
        Transport:&http.Transport{MaxIdleConns:16,MaxIdleConnsPerHost:8,MaxConnsPerHost:8,IdleConnTimeout:30*time.Second},
        CheckRedirect:func(_ *http.Request,_ []*http.Request)error{return http.ErrUseLastResponse}}
}
func request(ctx context.Context,c *http.Client,method,path string,target any)error{
    req,err:=http.NewRequestWithContext(ctx,method,apiBase+path,nil);if err!=nil{return err}
    resp,err:=c.Do(req);if err!=nil{return err};defer resp.Body.Close()
    if resp.StatusCode!=200{body,_:=io.ReadAll(io.LimitReader(resp.Body,1024));return fmt.Errorf("%s status %s: %s",path,resp.Status,body)}
    if target!=nil{return json.NewDecoder(io.LimitReader(resp.Body,256*1024)).Decode(target)}
    _,err=io.Copy(io.Discard,io.LimitReader(resp.Body,1024));return err
}
func fetch(ctx context.Context,c *http.Client,config configuration,k reportKey)(reportRow,error){
    var p reportRow
    if !validConfig(config){return p,errors.New("invalid configuration")}
    err:=request(ctx,c,http.MethodGet,fmt.Sprintf("/%s?category=%d&days=%d",config.Strategy,k.Category,k.Days),&p)
    return p,err
}
func setPool(ctx context.Context,c *http.Client,n int)error{
    return request(ctx,c,http.MethodPost,fmt.Sprintf("/pool?n=%d",n),nil)
}
var oracleOnce sync.Once
var oracleRows map[reportKey]reportRow
func oracle()map[reportKey]reportRow{oracleOnce.Do(func(){oracleRows=expectedReports()});return oracleRows}

func smoke()error{
    ctx,cancel:=context.WithTimeout(context.Background(),45*time.Second);defer cancel()
    c:=newClient();defer c.CloseIdleConnections()
    expected:=oracle()
    if err:=request(ctx,c,http.MethodPost,"/reset",nil);err!=nil{return err}
    total:=0
    for _,p:=range candidates{
        if err:=setPool(ctx,c,p.Pool);err!=nil{return err}
        for _,k:=range []reportKey{{0,7},{3,31},{11,31}}{
            r,err:=fetch(ctx,c,p,k);if err!=nil{return err}
            if r!=expected[k]{return fmt.Errorf("response mismatch %v %v: got %+v, expected %+v",p,k,r,expected[k])}
            total++
        }
    }
    var m counters
    if err:=request(ctx,c,http.MethodGet,"/metrics",&m);err!=nil{return err}
    if m.Requests!=int64(total)||m.DBQueries!=int64(total)||m.Aggregate!=9||m.Rollup!=9{return fmt.Errorf("unexpected counters %+v",m)}
    return printJSON(struct{Status string `json:"status"`;Metrics counters `json:"metrics"`;Sample reportRow `json:"sample_report"`}{"All six configurations match independent fixture oracle",m,expected[reportKey{3,31}]})
}
func plans()error{
    ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second);defer cancel()
    c:=newClient();defer c.CloseIdleConnections()
    out:=map[string]json.RawMessage{}
    for _,s:=range []string{"aggregate","rollup"}{
        var raw json.RawMessage
        err:=request(ctx,c,http.MethodGet,fmt.Sprintf("/plan?strategy=%s&category=3&days=31",s),&raw)
        if err!=nil{return err};out[s]=raw
    }
    return printJSON(out)
}
func waitUntil(ctx context.Context,t time.Time)error{
    if ctx.Err()!=nil{return ctx.Err()}
    d:=time.Until(t);if d<=0{return nil}
    timer:=time.NewTimer(d);defer timer.Stop()
    select{case<-timer.C:return nil;case<-ctx.Done():return ctx.Err()}
}
type waveAnswer struct{P reportRow;Latency float64;Late bool}
func executeWave(parent context.Context,c *http.Client,cfg configuration,keys []reportKey,expected map[reportKey]reportRow,release time.Time)([]waveAnswer,error){
    ctx,cancel:=context.WithCancel(parent);defer cancel()
    queue:=make(chan int,len(keys));for i:=range keys{queue<-i};close(queue)
    results:=make([]waveAnswer,len(keys));errCh:=make(chan error,8)
    var wg sync.WaitGroup
    for k:=0;k<8;k++{
        wg.Add(1)
        go func(){
            defer wg.Done()
            for i:=range queue{
                if ctx.Err()!=nil{return}
                p,err:=fetch(ctx,c,cfg,keys[i])
                if err==nil&&p!=expected[keys[i]]{err=fmt.Errorf("incorrect report %v",keys[i])}
                if err!=nil{errCh<-err;cancel();return}
                done:=time.Now();results[i]=waveAnswer{p,done.Sub(release).Seconds(),done.After(release.Add(deadline))}
            }
        }()
    }
    wg.Wait();close(errCh)
    for err:=range errCh{return nil,err}
    if err:=ctx.Err();err!=nil{return nil,err}
    for i,v:=range results{if v.P!=expected[keys[i]]{return nil,errors.New("missing response")}}
    return results,nil
}
func percentile95(v []float64)float64{
    if len(v)==0{return 0};sort.Float64s(v);return v[int(math.Ceil(.95*float64(len(v))))-1]
}
func fixedPolicy(c configuration)map[string]configuration{return map[string]configuration{"short":c,"long":c}}
func runTrial(parent context.Context,block int,profile,role string,policies map[string]configuration)(record,error){
    r:=record{Block:block,Role:role,Profile:profile}
    classes,err:=classesFor(profile,block);if err!=nil{return r,err}
    expected:=oracle()
    ctx,cancel:=context.WithTimeout(parent,trialTimeout);defer cancel()
    c:=newClient();defer c.CloseIdleConnections()
    if err=request(ctx,c,http.MethodPost,"/reset",nil);err!=nil{return r,err}
    start:=time.Now();r.Trial.Start=start.UTC()
    all:=make([]waveAnswer,0,requestsPerTrial)
    for wave,class:=range classes{
        config:=policies[class];if !validConfig(config){return r,errors.New("missing policy")}
        release:=start.Add(time.Duration(wave)*deadline)
        if err=waitUntil(ctx,release);err!=nil{return r,err}
        // Count pool reconfiguration overhead within the timed window.
        if err=setPool(ctx,c,config.Pool);err!=nil{return r,err}
        keys:=make([]reportKey,requestsPerWave)
        for i:=range keys{keys[i]=reportKey{(i+wave*3)%categories,daysFor(class)}}
        answers,err:=executeWave(ctx,c,config,keys,expected,release);if err!=nil{return r,err}
        row:=waveResult{Class:class,Config:config,Requests:len(answers)}
        lat:=make([]float64,0,len(answers))
        for _,a:=range answers{if a.Late{row.Misses++};row.Max=math.Max(row.Max,a.Latency);lat=append(lat,a.Latency)}
        row.P95=percentile95(lat);r.Misses+=row.Misses;r.Waves=append(r.Waves,row);all=append(all,answers...)
    }
    if err=waitUntil(ctx,start.Add(horizon));err!=nil{return r,err}
    ended:=time.Now();r.Trial.End=ended.UTC();r.Trial.WallSeconds=ended.Sub(start).Seconds()
    wall:=r.Trial.End.Sub(r.Trial.Start).Seconds()
    if wall>trialTimeout.Seconds()||math.Abs(wall-r.Trial.WallSeconds)>1{return r,errors.New("interrupted timing; keep Mac awake with caffeinate")}
    r.Trial.Workers=8;r.Trial.Jobs=len(all)
    digest:=sha256.New();lat:=make([]float64,0,len(all))
    for _,v:=range all{b,_:=json.Marshal(v.P);_,_=digest.Write(b);lat=append(lat,v.Latency)}
    r.Trial.Checksum=hex.EncodeToString(digest.Sum(nil));r.P95=percentile95(lat)
    if err=request(ctx,c,http.MethodGet,"/metrics",&r.Metrics);err!=nil{return r,err}
    if err=validateRecord(r);err!=nil{return r,err}
    return r,nil
}
func validateRecord(r record)error{
    classes,err:=classesFor(r.Profile,r.Block);if err!=nil{return err}
    duration:=r.Trial.End.Sub(r.Trial.Start)
    if duration<horizon||duration>trialTimeout||math.Abs(duration.Seconds()-r.Trial.WallSeconds)>1||
        len(r.Waves)!=waveCount||r.Trial.Jobs!=requestsPerTrial||r.Trial.Workers!=8||
        len(r.Trial.Checksum)!=64||!finite(r.Trial.WallSeconds)||!finite(r.P95)||r.P95<0{return errors.New("invalid timing/results")}
    if _,err=hex.DecodeString(r.Trial.Checksum);err!=nil{return err}
    totalMisses,aggregate,rollup,changes:=0,0,0,0
    lastPool:=8
    for i,w:=range r.Waves{
        if w.Class!=classes[i]||!validConfig(w.Config)||w.Requests!=requestsPerWave||w.Misses<0||w.Misses>w.Requests||
            !finite(w.P95)||!finite(w.Max)||w.P95<0||w.Max<w.P95{return errors.New("invalid wave")}
        if w.Config.Strategy=="aggregate"{aggregate+=w.Requests}else{rollup+=w.Requests}
        if lastPool!=w.Config.Pool{changes++;lastPool=w.Config.Pool}
        totalMisses+=w.Misses
    }
    m:=r.Metrics
    if r.Misses!=totalMisses||m.Requests!=int64(requestsPerTrial)||m.DBQueries!=m.Requests||
        m.Aggregate!=int64(aggregate)||m.Rollup!=int64(rollup)||m.WaitCount<0||!finite(m.WaitSeconds)||m.WaitSeconds<0||
        m.PoolChanges!=int64(changes)||m.OpenConnections<0||m.OpenConnections>8{return errors.New("API accounting mismatch")}
    return nil
}
func finite(x float64)bool{return !math.IsNaN(x)&&!math.IsInf(x,0)}
