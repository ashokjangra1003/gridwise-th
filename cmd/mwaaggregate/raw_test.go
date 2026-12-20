package main

import (
	"bytes"
	"strings"
	"testing"
)

func TestRawWaterKeepsOriginalValueAndSeparateSeries(t *testing.T) {
	a:=newAccumulator()
	p:=period{2024,1}
	a.months[p]=monthly{total:123456789,included:2}
	var b bytes.Buffer
	if err:=a.write(&b,[]period{p},unverifiedUnit);err!=nil{t.Fatal(err)}
	s:=b.String()
	if !strings.Contains(s,"water_billed_raw,123456789,source_unit_unverified,reported,"+rawDataset){t.Fatal(s)}
	if strings.Contains(s,",m3,"){t.Fatal("raw data asserted as cubic metres")}
}
