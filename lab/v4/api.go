package main

import (
    "container/list"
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
const productCount=6000
const cacheCapacity=256
type productSummary struct{
    ID int `json:"id"`
    Name string `json:"name"`
    Category int `json:"category"`
    PriceCents int64 `json:"price_cents"`
    Units int64 `json:"units_since_2026_11_01"`
    RevenueCents int64 `json:"revenue_cents_since_2026_11_01"`
}

// Baseline is a parameterized indexed query, not a deliberately inefficient
// N+1 implementation. A cache miss runs precisely the same SQL.
const summarySQL=`SELECT p.id,p.name,p.category,p.price_cents,
   COALESCE(SUM(s.qty),0)::bigint,
   COALESCE(SUM(s.qty::bigint*s.unit_cents),0)::bigint
FROM products p LEFT JOIN sales s
  ON s.product_id=p.id AND s.sale_day >= DATE '2026-11-01'
WHERE p.id=$1
GROUP BY p.id,p.name,p.category,p.price_cents`

// Independent fixture oracle for the load generator, precomputed before
// the observation interval. No work is skipped for the optimized arm.
func expected(id int)productSummary{
    price:=int64(1000+(id*37)%30000)
    p:=productSummary{ID:id,Name:fmt.Sprintf("Product %d",id),Category:id%12,PriceCents:price}
    for n:=1;n<=96;n++{
        if n%60>30{continue}
        qty:=int64(1+(id*7+n*3)%5)
        p.Units+=qty;p.RevenueCents+=qty*(price-int64(n%11*10))
    }
    return p
}
type cacheItem struct{ID int;Value productSummary}
type lru struct{
    mu sync.Mutex
    cap int
    items map[int]*list.Element
    order *list.List
}
func newLRU(capacity int)*lru{return &lru{cap:capacity,items:map[int]*list.Element{},order:list.New()}}
func(c *lru)get(id int)(productSummary,bool){
    c.mu.Lock();defer c.mu.Unlock()
    e,ok:=c.items[id];if !ok{return productSummary{},false}
    c.order.MoveToFront(e);return e.Value.(cacheItem).Value,true
}
func(c *lru)put(id int,p productSummary){
    c.mu.Lock();defer c.mu.Unlock()
    if e:=c.items[id];e!=nil{e.Value=cacheItem{id,p};c.order.MoveToFront(e);return}
    c.items[id]=c.order.PushFront(cacheItem{id,p})
    if c.order.Len()>c.cap{
        back:=c.order.Back();delete(c.items,back.Value.(cacheItem).ID);c.order.Remove(back)
    }
}
type counters struct{
    Requests int64 `json:"api_requests"`
    DBQueries int64 `json:"database_summary_queries"`
    CacheHits int64 `json:"cache_hits"`
}
type apiServer struct{
    db *sql.DB
    gate sync.RWMutex
    cache *lru
    requests atomic.Int64
    queries atomic.Int64
    hits atomic.Int64
}
func newAPI(db *sql.DB)*apiServer{return &apiServer{db:db,cache:newLRU(cacheCapacity)}}
func(a *apiServer)stats()counters{return counters{a.requests.Load(),a.queries.Load(),a.hits.Load()}}
func(a *apiServer)reset(){
    a.cache=newLRU(cacheCapacity);a.requests.Store(0);a.queries.Store(0);a.hits.Store(0)
}
func(a *apiServer)handler()http.Handler{
    mux:=http.NewServeMux()
    mux.HandleFunc("/health",func(w http.ResponseWriter,r *http.Request){
        ctx,cancel:=context.WithTimeout(r.Context(),time.Second);defer cancel()
        if a.db.PingContext(ctx)!=nil{http.Error(w,"database unavailable",503);return}
        w.WriteHeader(200)
    })
    // Only the isolated experimental network can access these controls.
    mux.HandleFunc("/reset",func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodPost{http.Error(w,"POST required",405);return}
        a.gate.Lock();defer a.gate.Unlock();a.reset();w.WriteHeader(200)
    })
    mux.HandleFunc("/metrics",func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodGet{http.Error(w,"GET required",405);return}
        a.gate.RLock();defer a.gate.RUnlock()
        w.Header().Set("Content-Type","application/json")
        _=json.NewEncoder(w).Encode(a.stats())
    })
    mux.HandleFunc("/direct",a.product(false));mux.HandleFunc("/cached",a.product(true))
    return mux
}
func(a *apiServer)product(cached bool)http.HandlerFunc{
    return func(w http.ResponseWriter,r *http.Request){
        if r.Method!=http.MethodGet{http.Error(w,"GET required",405);return}
        id,err:=strconv.Atoi(r.URL.Query().Get("id"))
        if err!=nil||id<1||id>productCount{http.Error(w,"invalid product",400);return}
        a.gate.RLock();defer a.gate.RUnlock()
        a.requests.Add(1)
        w.Header().Set("Content-Type","application/json")
        if cached{
            if value,ok:=a.cache.get(id);ok{a.hits.Add(1);_=json.NewEncoder(w).Encode(value);return}
        }
        ctx,cancel:=context.WithTimeout(r.Context(),4*time.Second);defer cancel()
        var p productSummary
        a.queries.Add(1)
        err=a.db.QueryRowContext(ctx,summarySQL,id).Scan(&p.ID,&p.Name,&p.Category,&p.PriceCents,&p.Units,&p.RevenueCents)
        if err!=nil{http.Error(w,"summary unavailable",503);return}
        if cached{a.cache.put(id,p)}
        _=json.NewEncoder(w).Encode(p)
    }
}
