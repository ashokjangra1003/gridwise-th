package gridwise

import (
	"math"
	"time"
)

func Demo() []Observation {
	var rows []Observation
	start:=time.Date(2022,1,1,0,0,0,0,time.UTC)
	for i:=0;i<48;i++ {
		season:=math.Sin(float64(i)*2*math.Pi/12)
		t:=start.AddDate(0,i,0)
		rows=append(rows,
			Observation{t,"DEMO_METRO","electricity_consumption",100000+float64(i)*250+6500*season,"MWh","synthetic","demo_v1","synthetic:demo-v1"},
			Observation{t,"DEMO_METRO","water_consumption",500000+float64(i)*700+20000*season,"m3","synthetic","demo_v1","synthetic:demo-v1"})
	}
	return rows
}
