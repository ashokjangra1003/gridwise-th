package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "fmt"
    "net/http"
    "strconv"
    "sync"
    "sync/atomic"
    "time"
)

const categories=12
type configuration struct {
    Strategy string `json:"strategy"`
    Pool int `json:"max_open_connections"`
}
var baseline=configuration{"aggregate",8}
var candidates=[]configuration{
    {"aggregate",2},{"aggregate",4},{"aggregate",8},
    {"rollup",2},{"rollup",4},{"rollup",8},
}
func validConfig(c configuration)bool{
    for _,v:=range candidates{if c==v{return true}}
    return false
}
func configKey(c configuration)string{return fmt.Sprintf("%s_%d",c.Strategy,c.Pool)}
func configByKey(k string)(configuration,bool){
    for _,v:=range candidates{if configKey(v)==k{return v,true}}
    return configuration{},false
}

type reportRow struct {
    Category int `json:"category"`
    Days int `json:"days"`
    SaleRows int64 `json:"sale_rows"`
    Units int64 `json:"units"`
    RevenueCents int64 `json:"revenue_cents"`
}

// Both paths are parameterized, indexed, and provide the same category report
// over the same as-of date. The rollup materializes daily sums in PostgreSQL.
const aggregateSQL=`SELECT COUNT(*)::bigint,COALESCE(SUM(s.qty),0)::bigint,
COALESCE(SUM(s.qty::bigint*s.unit_cents),0)::bigint
FROM products p JOIN sales s ON s.product_id=p.id
WHERE p.category=$1 AND s.sale_day>=DATE '2026-12-01'-($2::integer-1)
AND s.sale_day<=DATE '2026-12-01'`
const rollupSQL=`SELECT COALESCE(SUM(sale_rows),0)::bigint,COALESCE(SUM(units),0)::bigint,
COALESCE(SUM(revenue_cents),0)::bigint
FROM category_day_sales WHERE category=$1
AND sale_day>=DATE '2026-12-01'-($2::integer-1) AND sale_day<=DATE '2026-12-01'`
func queryFor(strategy string)string{
    if strategy=="aggregate"{return aggregateSQL}
    if strategy=="rollup"{return rollupSQL}
    return ""
}
type reportKey struct{Category,Days int}
func expectedReports()map[reportKey]reportRow{
    out:=map[reportKey]reportRow{}
    for cat:=0;cat<categories;cat++{
        for _,days:=range []int{7,31}{
            k:=reportKey{cat,days};out[k]=reportRow{Category:cat,Days:days}
        }
    }
    for id:=1;id<=6000;id++{
        price:=int64(1000+(id*37)%30000)
        for n:=1;n<=96;n++{
            qty:=int64(1+(id*7+n*3)%5)
            cents:=price-int64(n%11*10)
            for _,days:=range []int{7,31}{
                if n%60>=days{continue}
                k:=reportKey{id%12,days};r:=out[k]
                r.SaleRows++;r.Units+=qty;r.RevenueCents+=qty*cents
                out[k]=r
            }
        }
    }
    return out
}

type counters struct {
    Requests int64 `json:"api_requests"`
    DBQueries int64 `json:"database_queries"`
    Aggregate int64 `json:"aggregate_queries"`
    Rollup int64 `json:"rollup_queries"`
    WaitCount int64 `json:"pool_wait_count"`
    WaitSeconds float64 `json:"pool_wait_seconds"`
    OpenConnections int `json:"open_connections_end"`
    PoolChanges int64 `json:"pool_changes"`
}
type apiServer struct{
    db *sql.DB
    gate sync.RWMutex
    pool int
    since sql.DBStats
    requests atomic.Int64
    agg atomic.Int64
    roll atomic.Int64
    changes atomic.Int64
}
func newAPI(db *sql.DB)*apiServer{return &apiServer{db:db,pool:8,since:db.Stats()}}
func(a *apiServer)configure(n int){
    if n==a.pool{return}
    a.db.SetMaxOpenConns(n)
    a.db.SetMaxIdleConns(n)
    a.pool=n
    a.changes.Add(1)
}
func(a *apiServer)reset(){
    // Standardize initial idle connections; no database buffer-cache flush.
    a.db.SetMaxIdleConns(0)
    a.configure(8)
    a.db.SetMaxIdleConns(8)
    a.since=a.db.Stats()
    a.requests.Store(0);a.agg.Store(0);a.roll.Store(0);a.changes.Store(0)
}
func(a *apiServer)metrics()counters{
    s:=a.db.Stats()
    return counters{Requests:a.requests.Load(),DBQueries:a.agg.Load()+a.roll.Load(),
        Aggregate:a.agg.Load(),Rollup:a.roll.Load(),WaitCount:s.WaitCount-a.since.WaitCount,
        WaitSeconds:(s.WaitDuration-a.since.WaitDuration).Seconds(),
        OpenConnections:s.OpenConnections,PoolChanges:a.changes.Load()}
}
func(a *apiServer)handler()http.Handler{
    mux:=http.NewServeMux()
    mux.HandleFunc("/health",func(w http.ResponseWriter,r *http.Request){
        ctx,cancel:=context.WithTimeout(r.Context(),time.Second);defer cancel()
        if a.db.PingContext(ctx)!=nil{http.Error(w,"database unavailable",503);return};w.WriteHeader(200)
    })
    mux.HandleFunc("/reset",func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodPost{http.Error(w,"POST required",405);return}
        a.gate.Lock();defer a.gate.Unlock();a.reset();w.WriteHeader(200)
    })
    mux.HandleFunc("/pool",func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodPost{http.Error(w,"POST required",405);return}
        n,err:=strconv.Atoi(r.URL.Query().Get("n"))
        if err!=nil||(n!=2&&n!=4&&n!=8){http.Error(w,"invalid pool",400);return}
        a.gate.Lock();defer a.gate.Unlock();a.configure(n);w.WriteHeader(200)
    })
    mux.HandleFunc("/metrics",func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodGet{http.Error(w,"GET required",405);return}
        a.gate.RLock();defer a.gate.RUnlock()
        w.Header().Set("Content-Type","application/json");_=json.NewEncoder(w).Encode(a.metrics())
    })
    mux.HandleFunc("/aggregate",a.report("aggregate"))
    mux.HandleFunc("/rollup",a.report("rollup"))
    mux.HandleFunc("/plan",a.plan)
    return mux
}
func parseKey(r *http.Request)(reportKey,bool){
    category,e1:=strconv.Atoi(r.URL.Query().Get("category"))
    days,e2:=strconv.Atoi(r.URL.Query().Get("days"))
    return reportKey{category,days},e1==nil&&e2==nil&&category>=0&&category<categories&&(days==7||days==31)
}
func(a *apiServer)report(strategy string)http.HandlerFunc{
    return func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodGet{http.Error(w,"GET required",405);return}
        k,ok:=parseKey(r);if !ok{http.Error(w,"invalid report range",400);return}
        a.gate.RLock();defer a.gate.RUnlock()
        ctx,cancel:=context.WithTimeout(r.Context(),4*time.Second);defer cancel()
        row:=reportRow{Category:k.Category,Days:k.Days}
        a.requests.Add(1)
        if strategy=="aggregate"{a.agg.Add(1)}else{a.roll.Add(1)}
        err:=a.db.QueryRowContext(ctx,queryFor(strategy),k.Category,k.Days).Scan(&row.SaleRows,&row.Units,&row.RevenueCents)
        if err!=nil{http.Error(w,"report unavailable",503);return}
        w.Header().Set("Content-Type","application/json");_=json.NewEncoder(w).Encode(row)
    }
}
// Read-only plan diagnostics in the isolated lab; the SQL is from fixed
// constants, not passed by a caller. Run outside energy observation windows.
func(a *apiServer)plan(w http.ResponseWriter,r *http.Request){
    if r.Method!=http.MethodGet{http.Error(w,"GET required",405);return}
    k,ok:=parseKey(r);q:=queryFor(r.URL.Query().Get("strategy"))
    if !ok||q==""{http.Error(w,"invalid plan",400);return}
    a.gate.RLock();defer a.gate.RUnlock()
    ctx,cancel:=context.WithTimeout(r.Context(),4*time.Second);defer cancel()
    var raw []byte
    err:=a.db.QueryRowContext(ctx,"EXPLAIN (ANALYZE, BUFFERS, FORMAT JSON) "+q,k.Category,k.Days).Scan(&raw)
    if err!=nil||!json.Valid(raw){http.Error(w,"plan unavailable",503);return}
    w.Header().Set("Content-Type","application/json");_,_=w.Write(raw)
}
