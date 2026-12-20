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

const version="gridwise-real-query-v4"
const requestsPerWave=800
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
    Jobs int `json:"completed_requests"`
    Start time.Time `json:"start_utc"`
    End time.Time `json:"end_utc"`
    WallSeconds float64 `json:"wall_seconds"`
    Checksum string `json:"response_checksum"`
}
type evaluation struct {Role string;Trial trial}
type waveResult struct {
    Class string `json:"request_pattern"`
    Mode string `json:"mode"`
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
func validMode(m string)bool{return m=="direct"||m=="cache"}
func validClass(c string)bool{return c=="hot"||c=="cold"}

func classesFor(profile string,block int)([]string,error){
    switch profile{
    case "hot":return []string{"hot","hot","hot","hot"},nil
    case "cold":return []string{"cold","cold","cold","cold"},nil
    case "mixed":
        if block<1||block>blockCount{return nil,errors.New("invalid block")}
        options:=[][]string{
            {"hot","cold","hot","cold"},
            {"cold","hot","hot","hot"},
            {"hot","cold","cold","cold"},
            {"cold","hot","cold","hot"},
            {"hot","hot","cold","hot"},
        }
        return options[(block-1)%len(options)],nil
    default:return nil,errors.New("invalid workload profile")
    }
}
func productID(class string,wave,i int)int{
    if class=="hot"{return 1+(i%32)}
    return 1001+wave*requestsPerWave+i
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
    if target!=nil{return json.NewDecoder(io.LimitReader(resp.Body,8192)).Decode(target)}
    _,err=io.Copy(io.Discard,io.LimitReader(resp.Body,1024));return err
}
func fetch(ctx context.Context,c *http.Client,mode string,id int)(productSummary,error){
    var p productSummary
    if !validMode(mode){return p,errors.New("invalid mode")}
    path:="/direct";if mode=="cache"{path="/cached"}
    err:=request(ctx,c,http.MethodGet,fmt.Sprintf("%s?id=%d",path,id),&p)
    return p,err
}
func smoke()error{
    ctx,cancel:=context.WithTimeout(context.Background(),20*time.Second);defer cancel()
    c:=newClient();defer c.CloseIdleConnections()
    if err:=request(ctx,c,http.MethodPost,"/reset",nil);err!=nil{return err}
    for _,mode:=range []string{"direct","cache","cache"}{
        p,err:=fetch(ctx,c,mode,1);if err!=nil{return err}
        if p!=expected(1){return errors.New("SQL result differs from fixture oracle")}
    }
    var m counters
    if err:=request(ctx,c,http.MethodGet,"/metrics",&m);err!=nil{return err}
    if m!=(counters{3,2,1}){return fmt.Errorf("unexpected counters %+v",m)}
    return printJSON(struct{Status string `json:"status"`;Metrics counters `json:"metrics"`;Product productSummary `json:"sample_product"`}{"SQL/API/cache match independent fixture oracle",m,expected(1)})
}
func waitUntil(ctx context.Context,t time.Time)error{
    if ctx.Err()!=nil{return ctx.Err()}
    d:=time.Until(t);if d<=0{return nil}
    timer:=time.NewTimer(d);defer timer.Stop()
    select{case<-timer.C:return nil;case<-ctx.Done():return ctx.Err()}
}
type waveAnswer struct{P productSummary;Latency float64;Late bool}
func executeWave(parent context.Context,c *http.Client,mode string,ids []int,oracle []productSummary,release time.Time)([]waveAnswer,error){
    ctx,cancel:=context.WithCancel(parent);defer cancel()
    queue:=make(chan int,len(ids));for i:=range ids{queue<-i};close(queue)
    results:=make([]waveAnswer,len(ids))
    errCh:=make(chan error,8)
    var wg sync.WaitGroup
    for k:=0;k<8;k++{
        wg.Add(1)
        go func(){
            defer wg.Done()
            for i:=range queue{
                if ctx.Err()!=nil{return}
                p,err:=fetch(ctx,c,mode,ids[i])
                if err==nil&&p!=oracle[ids[i]]{err=fmt.Errorf("incorrect product response %d",ids[i])}
                if err!=nil{errCh<-err;cancel();return}
                done:=time.Now()
                results[i]=waveAnswer{p,done.Sub(release).Seconds(),done.After(release.Add(deadline))}
            }
        }()
    }
    wg.Wait();close(errCh)
    for err:=range errCh{return nil,err}
    if err:=ctx.Err();err!=nil{return nil,err}
    for i,v:=range results{if v.P.ID!=ids[i]{return nil,errors.New("missing response")}}
    return results,nil
}
func percentile95(v []float64)float64{
    if len(v)==0{return 0}
    sort.Float64s(v)
    return v[int(math.Ceil(.95*float64(len(v))))-1]
}
func runTrial(parent context.Context,block int,profile,role string,policies map[string]string)(record,error){
    r:=record{Block:block,Role:role,Profile:profile}
    classes,err:=classesFor(profile,block);if err!=nil{return r,err}
    ctx,cancel:=context.WithTimeout(parent,trialTimeout);defer cancel()
    c:=newClient();defer c.CloseIdleConnections()
    oracle:=make([]productSummary,productCount+1)
    for i:=1;i<=productCount;i++{oracle[i]=expected(i)}
    if err=request(ctx,c,http.MethodPost,"/reset",nil);err!=nil{return r,err}
    start:=time.Now()
    r.Trial.Start=start.UTC()
    all:=make([]waveAnswer,0,requestsPerTrial)
    for wave,class:=range classes{
        mode:=policies[class];if !validMode(mode){return r,errors.New("missing policy")}
        release:=start.Add(time.Duration(wave)*deadline)
        if err=waitUntil(ctx,release);err!=nil{return r,err}
        ids:=make([]int,requestsPerWave)
        for i:=range ids{ids[i]=productID(class,wave,i)}
        answers,err:=executeWave(ctx,c,mode,ids,oracle,release);if err!=nil{return r,err}
        row:=waveResult{Class:class,Mode:mode,Requests:len(answers)}
        lat:=make([]float64,0,len(answers))
        for _,a:=range answers{
            if a.Late{row.Misses++}
            row.Max=math.Max(row.Max,a.Latency);lat=append(lat,a.Latency)
        }
        row.P95=percentile95(lat);r.Misses+=row.Misses;r.Waves=append(r.Waves,row)
        all=append(all,answers...)
    }
    if err=waitUntil(ctx,start.Add(horizon));err!=nil{return r,err}
    ended:=time.Now()
    r.Trial.End=ended.UTC();r.Trial.WallSeconds=ended.Sub(start).Seconds()
    // Reject sleep/clock jumps before preserving invalid observations.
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
        len(r.Trial.Checksum)!=64||!finite(r.Trial.WallSeconds)||!finite(r.P95)||r.P95<0{
        return errors.New("invalid timing/results")
    }
    if _,err=hex.DecodeString(r.Trial.Checksum);err!=nil{return err}
    totalMisses:=0;directRequests:=0
    for i,w:=range r.Waves{
        if w.Class!=classes[i]||!validMode(w.Mode)||w.Requests!=requestsPerWave||w.Misses<0||w.Misses>w.Requests||
            !finite(w.P95)||!finite(w.Max)||w.P95<0||w.Max<w.P95{return errors.New("invalid wave")}
        if (r.Role=="direct"||r.Role=="cache")&&w.Mode!=r.Role{return errors.New("fixed policy changed")}
        if w.Mode=="direct"{directRequests+=w.Requests}
        totalMisses+=w.Misses
    }
    m:=r.Metrics
    if r.Misses!=totalMisses||m.Requests!=int64(requestsPerTrial)||m.CacheHits<0||
        m.DBQueries<int64(directRequests)||m.DBQueries+m.CacheHits!=m.Requests{return errors.New("API accounting mismatch")}
    return nil
}
func finite(x float64)bool{return !math.IsNaN(x)&&!math.IsInf(x,0)}
