package main

import (
	"encoding/json"
	"errors"
	"flag"
	"fmt"
	"io"
	"os"
)

func run(args []string)error{
	fs:=flag.NewFlagSet("gridcapacity",flag.ContinueOnError)
	path:=fs.String("scenario","examples/scenario-demo.json","synthetic scenario JSON")
	if err:=fs.Parse(args);err!=nil{return err}
	f,err:=os.Open(*path);if err!=nil{return err}
	defer f.Close()
	dec:=json.NewDecoder(f);dec.DisallowUnknownFields()
	var s Scenario
	if err=dec.Decode(&s);err!=nil{return fmt.Errorf("invalid scenario: %w",err)}
	var extra any
	if err=dec.Decode(&extra);err!=io.EOF{return fmt.Errorf("expected one JSON document")}
	r,err:=Plan(s);if err!=nil{return err}
	enc:=json.NewEncoder(os.Stdout);enc.SetIndent("","  ")
	return enc.Encode(r)
}

func main(){
	if err:=run(os.Args[1:]);err!=nil && !errors.Is(err,flag.ErrHelp){fmt.Fprintln(os.Stderr,"gridcapacity:",err);os.Exit(1)}
}
