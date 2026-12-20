package main

import (
    "context"
    "database/sql"
    "encoding/json"
    "errors"
    "fmt"
    "log"
    "net/http"
    "os"
    "time"
    _ "github.com/jackc/pgx/v5/stdlib"
)

func main() {
    if err:=execute(os.Args[1:]);err!=nil{log.Print(err);os.Exit(1)}
}
func execute(args []string)error {
    if len(args)==0{return errors.New("commands: serve, health, smoke, plans, calibrate, learn, evaluate, report, maintenance")}
    switch args[0] {
    case "serve":return serve()
    case "health":
        c:=&http.Client{Timeout:2*time.Second}
        r,err:=c.Get("http://127.0.0.1:8080/health");if err!=nil{return err};defer r.Body.Close()
        if r.StatusCode!=200{return errors.New("unhealthy")};return nil
    case "smoke":return smoke()
    case "plans":return plans()
    case "maintenance":return maintenance(args[1:])
    case "calibrate":return calibrate(args[1:])
    case "learn":return learn(args[1:])
    case "evaluate":return evaluate(args[1:])
    case "report":return report(args[1:])
    default:return fmt.Errorf("unknown command %q",args[0])
    }
}
func serve()error{
    dsn:=os.Getenv("DATABASE_URL")
    if dsn==""{return errors.New("DATABASE_URL required")}
    db,err:=sql.Open("pgx",dsn);if err!=nil{return err};defer db.Close()
    db.SetMaxOpenConns(8);db.SetMaxIdleConns(8)
    ctx,cancel:=context.WithTimeout(context.Background(),10*time.Second);defer cancel()
    if err=db.PingContext(ctx);err!=nil{return err}
    api:=newAPI(db)
    server:=http.Server{Addr:":8080",Handler:api.handler(),ReadHeaderTimeout:3*time.Second,
        ReadTimeout:5*time.Second,WriteTimeout:6*time.Second,IdleTimeout:30*time.Second}
    return server.ListenAndServe()
}
func printJSON(v any)error{e:=json.NewEncoder(os.Stdout);e.SetIndent("","  ");return e.Encode(v)}
