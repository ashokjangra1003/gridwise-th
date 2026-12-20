package main

import (
	"context"
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"time"

	"gridwise-th/internal/gridwise"
)

func read(path string)([]gridwise.Observation,error){
	f,err:=os.Open(path);if err!=nil{return nil,err};defer f.Close()
	return gridwise.ReadCSV(f)
}

func write(path string,rows []gridwise.Observation)error{
	if path==""{return errors.New("-out is required")}
	if err:=gridwise.ValidateAll(rows);err!=nil{return err}
	if err:=os.MkdirAll(filepath.Dir(path),0755);err!=nil{return err}
	f,err:=os.CreateTemp(filepath.Dir(path),".gridwise-*.csv");if err!=nil{return err}
	defer os.Remove(f.Name())
	if err=gridwise.WriteCSV(f,rows);err!=nil{f.Close();return err}
	if err=f.Close();err!=nil{return err}
	if err=os.Rename(f.Name(),path);err!=nil{return err}
	fmt.Printf("Wrote %d validated observations to %s\n",len(rows),path)
	return nil
}

func usage(w io.Writer){
	fmt.Fprintln(w,`GridWise TH — regional resource research prototype
Commands:
  demo      Generate reproducible synthetic monthly observations
  import    Convert official monthly CSV to normalized observations
  validate  Validate normalized observations
  weather   Fetch historical daily weather and aggregate by month
  forecast  Compare demand forecasts using held-out months
Run gridwise <command> -h for options.`)
}

func run(args []string)error{
	if len(args)==0{usage(os.Stdout);return nil}
	cmd:=args[0]
	fs:=flag.NewFlagSet(cmd,flag.ContinueOnError)
	switch cmd{
	case "demo":
		out:=fs.String("out","data/normalized/demo.csv","output CSV")
		if err:=fs.Parse(args[1:]);err!=nil{return err}
		return write(*out,gridwise.Demo())
	case "validate":
		file:=fs.String("file","","normalized CSV")
		if err:=fs.Parse(args[1:]);err!=nil{return err}
		rows,err:=read(*file);if err!=nil{return err}
		fmt.Printf("Validated %d observations\n",len(rows));return nil
	case "import":
		var c gridwise.ImportConfig
		file:=fs.String("file","","raw CSV")
		out:=fs.String("out","","normalized output path")
		fs.StringVar(&c.Region,"region","","geographic scope (be precise)")
		fs.StringVar(&c.Metric,"metric","","electricity_consumption or water_consumption")
		fs.StringVar(&c.Dataset,"dataset","","stable source/series ID")
		fs.StringVar(&c.SourceURL,"source-url","","official source URL")
		fs.StringVar(&c.PeriodCol,"period-col","","YYYY-MM or YYYY-MM-01 column")
		fs.StringVar(&c.YearCol,"year-col","","year column (supports Thai Buddhist Era)")
		fs.StringVar(&c.MonthCol,"month-col","","month column (number or English name)")
		fs.StringVar(&c.ValueCol,"value-col","","numeric measurement column")
		fs.StringVar(&c.UnitCol,"unit-col","","unit column")
		fs.StringVar(&c.Unit,"unit","","fixed unit if no unit column")
		fs.StringVar(&c.FilterCol,"filter-col","","optional sector/area filter column")
		fs.StringVar(&c.FilterValue,"filter-value","","exact case-insensitive filter value")
		if err:=fs.Parse(args[1:]);err!=nil{return err}
		if c.Metric!="electricity_consumption" && c.Metric!="water_consumption"{return errors.New("use a consumption metric for official CSV imports")}
		f,err:=os.Open(*file);if err!=nil{return err};defer f.Close()
		rows,err:=gridwise.ImportCSV(f,c);if err!=nil{return err}
		return write(*out,rows)
	case "weather":
		lat:=fs.Float64("lat",13.7563,"representative latitude")
		lon:=fs.Float64("lon",100.5018,"representative longitude")
		region:=fs.String("region","Bangkok","study area label")
		start:=fs.String("start","","first day of first month YYYY-MM-DD")
		end:=fs.String("end","","last day of last month YYYY-MM-DD")
		out:=fs.String("out","data/normalized/weather.csv","output CSV")
		if err:=fs.Parse(args[1:]);err!=nil{return err}
		from,err:=time.Parse(time.DateOnly,*start);if err!=nil{return err}
		to,err:=time.Parse(time.DateOnly,*end);if err!=nil{return err}
		rows,err:=gridwise.FetchWeather(context.Background(),*lat,*lon,*region,from,to);if err!=nil{return err}
		return write(*out,rows)
	case "forecast":
		file:=fs.String("file","data/normalized/demo.csv","normalized CSV")
		dataset:=fs.String("dataset","demo_v1","source ID")
		region:=fs.String("region","DEMO_METRO","region")
		metric:=fs.String("metric","electricity_consumption","consumption metric")
		if err:=fs.Parse(args[1:]);err!=nil{return err}
		rows,err:=read(*file);if err!=nil{return err}
		result,err:=gridwise.Forecast(rows,*dataset,*region,*metric);if err!=nil{return err}
		enc:=json.NewEncoder(os.Stdout);enc.SetIndent("","  ");return enc.Encode(result)
	case "help","-h","--help":usage(os.Stdout);return nil
	default:return fmt.Errorf("unknown command %q",cmd)
	}
}

func main(){
	if err:=run(os.Args[1:]);err!=nil && !errors.Is(err,flag.ErrHelp){fmt.Fprintln(os.Stderr,"gridwise:",err);os.Exit(1)}
}
