package render

import (
	"math"
	"time"
)

func round2(v float64) float64 {
	r := math.Round(v*100) / 100
	if r == 0 {
		return 0
	}
	return r
}

func pointDays(prev, cur ReplayPoint) float64 {
	if prev.Unix > 0 && cur.Unix > 0 {
		d := float64(cur.Unix-prev.Unix) / 86400.0
		if d < 0 {
			return 0
		}
		return d
	}
	t0, err0 := time.Parse("2006-01-02", prev.Date)
	t1, err1 := time.Parse("2006-01-02", cur.Date)
	if err0 == nil && err1 == nil {
		d := t1.Sub(t0).Hours() / 24.0
		if d < 0 {
			return 0
		}
		return d
	}
	return 0
}

// ComputeReplayTrends calculates per-checkpoint deltas, velocity, trailing
// moving-average velocity, weighted trailing deletion ratio, and acceleration.
func ComputeReplayTrends(res *ReplayResult, maWindow int) {
	if maWindow < 1 {
		maWindow = 3
	}
	res.MAWindow = maWindow
	res.PeakProdLOC = 0
	res.PeakVel = 0
	res.PeakAccel = 0
	res.EndVel = 0
	res.EndAccel = 0
	res.EndMADelPct = 0

	n := len(res.Points)
	if n == 0 {
		return
	}

	rawVel := make([]float64, n)
	rawMA := make([]float64, n)
	rawDel := make([]float64, n)
	rawAcc := make([]float64, n)

	res.PeakProdLOC = res.Points[0].ProdLOC
	haveVel := false
	haveAcc := false

	for i := range res.Points {
		p := &res.Points[i]
		if p.ProdLOC > res.PeakProdLOC {
			res.PeakProdLOC = p.ProdLOC
		}
		if i == 0 {
			p.DeltaCommits = 0
			p.DeltaDays = 0
			p.NetLOC = 0
			p.VelPerCommit = 0
			p.VelPerDay = 0
			p.MAVel = 0
			p.MADelPct = 0
			p.Accel = 0
			continue
		}

		prev := res.Points[i-1]
		dc := p.Index - prev.Index
		if dc < 0 {
			dc = 0
		}
		dd := pointDays(prev, *p)
		effDays := math.Max(dd, 0.25)
		net := p.ProdLOC - prev.ProdLOC

		var vpc float64
		if dc > 0 {
			vpc = float64(net) / float64(dc)
		}
		vpd := float64(net) / effDays

		rawVel[i] = vpc

		start := max(1, i-maWindow+1)
		velSum := 0.0
		velCnt := 0
		addSum := 0
		delSum := 0
		for j := start; j <= i; j++ {
			velSum += rawVel[j]
			velCnt++
			addSum += res.Points[j].Added
			delSum += res.Points[j].Deleted
		}
		if velCnt > 0 {
			rawMA[i] = velSum / float64(velCnt)
		}
		if addSum > 0 {
			rawDel[i] = float64(delSum) * 100.0 / float64(addSum)
		}
		if i >= 2 {
			rawAcc[i] = rawMA[i] - rawMA[i-1]
		}

		p.DeltaCommits = dc
		p.DeltaDays = round2(dd)
		p.NetLOC = net
		p.VelPerCommit = round2(vpc)
		p.VelPerDay = round2(vpd)
		p.MAVel = round2(rawMA[i])
		p.MADelPct = round2(rawDel[i])
		p.Accel = round2(rawAcc[i])

		if !haveVel || vpc > res.PeakVel {
			res.PeakVel = vpc
			haveVel = true
		}
		if i >= 2 {
			if !haveAcc || rawAcc[i] > res.PeakAccel {
				res.PeakAccel = rawAcc[i]
				haveAcc = true
			}
		}
	}

	res.PeakVel = round2(res.PeakVel)
	res.PeakAccel = round2(res.PeakAccel)
	if n >= 2 {
		res.EndVel = round2(rawMA[n-1])
		res.EndAccel = round2(rawAcc[n-1])
		res.EndMADelPct = round2(rawDel[n-1])
	}
}
