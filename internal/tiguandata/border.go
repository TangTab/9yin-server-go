package tiguandata

import (
	"bufio"
	"bytes"
	"fmt"
	"math"
	"path/filepath"
	"strconv"
	"strings"

	"github.com/lizhanyin/9yin-server-go/internal/sharedata"
)

// BorderPoint 馆界的一个顶点（ini/ui/tiguan/border_point.ini 的 e=x,y,z；y 是地形
// 高度——怪刷的高度取它，出馆落点离馆界几十到两百米，高度对不上。二维的界内判定
// 不用它）。
type BorderPoint struct {
	X float32
	Y float32
	Z float32
}

// Borders 馆号 → 馆界多边形。
type Borders map[int][]BorderPoint

// LoadBorders 读馆界：坏顶点跳过，不足三个顶点的节丢弃。原文走 sharedata.ReadTextFile
// ——这份表在数据根的 ini/ui 下，部署根里只在资源包里，os.Open 直读不到。
func LoadBorders(path string) (Borders, error) {
	data, err := sharedata.ReadTextFile(path)
	if err != nil {
		return nil, fmt.Errorf("tiguan: 读馆界 %s: %w", filepath.ToSlash(path), err)
	}
	result := Borders{}
	section := 0
	sc := bufio.NewScanner(bytes.NewReader(data))
	sc.Buffer(make([]byte, 64*1024), 8*1024*1024)
	coord := func(s string) (float64, error) { return strconv.ParseFloat(strings.TrimSpace(s), 32) }
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" || strings.HasPrefix(line, ";") || strings.HasPrefix(line, "//") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section, _ = strconv.Atoi(strings.TrimSpace(line[1 : len(line)-1]))
			continue
		}
		if section <= 0 || len(line) < 2 || !strings.EqualFold(line[:2], "e=") {
			continue
		}
		parts := strings.Split(line[2:], ",")
		if len(parts) < 3 {
			continue
		}
		x, errX := coord(parts[0])
		z, errZ := coord(parts[2])
		if errX != nil || errZ != nil {
			continue
		}
		y, _ := coord(parts[1]) // 高度缺了 / 坏了当 0（只影响刷怪高度）
		result[section] = append(result[section], BorderPoint{X: float32(x), Y: float32(y), Z: float32(z)})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("tiguan: 读馆界 %s: %w", filepath.ToSlash(path), err)
	}
	for id, points := range result {
		if len(points) < 3 {
			delete(result, id)
		}
	}
	return result, nil
}

// Contains (x, z) 在不在某座馆的馆界里（射线法；顶点不足三个＝不在）。
func (b Borders) Contains(guan int, x, z float64) bool {
	if len(b[guan]) < 3 {
		return false
	}
	return contains(b[guan], x, z)
}

// contains 射线法（边界上的点算不在——半开约定）。
func contains(points []BorderPoint, x, z float64) bool {
	inside := false
	j := len(points) - 1
	for i := range points {
		pi, pj := points[i], points[j]
		if (float64(pi.Z) > z) != (float64(pj.Z) > z) &&
			x < float64(pj.X-pi.X)*(z-float64(pi.Z))/float64(pj.Z-pi.Z)+float64(pi.X) {
			inside = !inside
		}
		j = i
	}
	return inside
}

// Center 馆界的刷怪点与高度：面积重心＋顶点平均高度。重心在非凸馆界上会落到界外
// （真表里馆 2 / 20 / 21 / 27 是这样），那就改取馆界里离边最远的一个格点，高度取离它
// 最近的顶点的。没有馆界＝false。
func (b Borders) Center(guan int) (x, y, z float64, ok bool) {
	points := b[guan]
	if len(points) < 3 {
		return 0, 0, 0, false
	}
	var area, cx, cz, sy float64
	j := len(points) - 1
	for i := range points {
		pi, pj := points[i], points[j]
		cross := float64(pi.X)*float64(pj.Z) - float64(pj.X)*float64(pi.Z)
		area += cross
		cx += (float64(pi.X) + float64(pj.X)) * cross
		cz += (float64(pi.Z) + float64(pj.Z)) * cross
		sy += float64(pi.Y)
		j = i
	}
	if area != 0 {
		cx, cz = cx/(3*area), cz/(3*area)
		if contains(points, cx, cz) {
			return cx, sy / float64(len(points)), cz, true
		}
	}
	x, z = interior(points)
	near, nearDist := points[0], math.MaxFloat64
	for _, p := range points {
		if dist := math.Hypot(float64(p.X)-x, float64(p.Z)-z); dist < nearDist {
			near, nearDist = p, dist
		}
	}
	return x, float64(near.Y), z, true
}

// interior 多边形内部离边最远的一个格点（16×16 粗格）。一个都取不到（细到格点全落在
// 边上 / 外面）退回首个顶点。
func interior(points []BorderPoint) (x, z float64) {
	minX, maxX := float64(points[0].X), float64(points[0].X)
	minZ, maxZ := float64(points[0].Z), float64(points[0].Z)
	for _, p := range points {
		minX, maxX = math.Min(minX, float64(p.X)), math.Max(maxX, float64(p.X))
		minZ, maxZ = math.Min(minZ, float64(p.Z)), math.Max(maxZ, float64(p.Z))
	}
	const steps = 16
	px, pz, best := float64(points[0].X), float64(points[0].Z), -1.0
	for i := 0; i <= steps; i++ {
		for j := 0; j <= steps; j++ {
			cx := minX + (maxX-minX)*float64(i)/steps
			cz := minZ + (maxZ-minZ)*float64(j)/steps
			if !contains(points, cx, cz) {
				continue
			}
			dist := math.MaxFloat64
			for k, a := range points {
				bp := points[(k+1)%len(points)]
				if d := segmentDistance(cx, cz, float64(a.X), float64(a.Z), float64(bp.X), float64(bp.Z)); d < dist {
					dist = d
				}
			}
			if dist > best {
				px, pz, best = cx, cz, dist
			}
		}
	}
	return px, pz
}

// segmentDistance 点到线段的最短距离。
func segmentDistance(px, pz, ax, az, bx, bz float64) float64 {
	dx, dz := bx-ax, bz-az
	length := dx*dx + dz*dz
	if length == 0 {
		return math.Hypot(px-ax, pz-az)
	}
	t := math.Max(0, math.Min(1, ((px-ax)*dx+(pz-az)*dz)/length))
	return math.Hypot(px-(ax+t*dx), pz-(az+t*dz))
}
