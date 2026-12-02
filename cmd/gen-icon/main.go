// Command gen-icon 生成应用图标：蓝色圆角方块上放一枚白色数据库标记。
//
// 用法：
//
//	go run ./cmd/gen-icon                    # 用默认变体生成 build/appicon.png
//	go run ./cmd/gen-icon -all               # 生成全部配色变体到 build/icon-variants
//	go run ./cmd/gen-icon -variant=3 -out=x.png
package main

import (
	"flag"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"math"
	"os"
	"path/filepath"
)

const (
	size    = 1024
	samples = 3
)

type rgba struct{ r, g, b, a float64 }

func (c rgba) over(dst rgba) rgba {
	outA := c.a + dst.a*(1-c.a)
	if outA == 0 {
		return rgba{}
	}
	return rgba{
		r: (c.r*c.a + dst.r*dst.a*(1-c.a)) / outA,
		g: (c.g*c.a + dst.g*dst.a*(1-c.a)) / outA,
		b: (c.b*c.a + dst.b*dst.a*(1-c.a)) / outA,
		a: outA,
	}
}

func smoothstep(edge0, edge1, x float64) float64 {
	t := math.Max(0, math.Min(1, (x-edge0)/(edge1-edge0)))
	return t * t * (3 - 2*t)
}

func mix(a, b rgba, t float64) rgba {
	return rgba{
		r: a.r + (b.r-a.r)*t,
		g: a.g + (b.g-a.g)*t,
		b: a.b + (b.b-a.b)*t,
		a: a.a + (b.a-a.a)*t,
	}
}

func roundedRectSDF(x, y, half, radius float64) float64 {
	qx := math.Abs(x) - (half - radius)
	qy := math.Abs(y) - (half - radius)
	ox := math.Max(qx, 0)
	oy := math.Max(qy, 0)
	return math.Hypot(ox, oy) + math.Min(math.Max(qx, qy), 0) - radius
}

func ellipseDistance(x, y, cx, cy, rx, ry float64) float64 {
	return math.Hypot((x-cx)/rx, (y-cy)/ry)
}

// variant 描述一套配色与形状比例。
type variant struct {
	name     string
	bgTop    rgba
	bgBottom rgba
	corner   float64
	// diagonal 表示渐变沿对角线而不是纯纵向。
	diagonal bool
	rx       float64
	ry       float64
	// height 是柱体高度，零值按 bodyHeight 处理。
	height float64
	slot   float64
}

const bodyHeight = 0.52

var variants = []variant{
	{
		name:     "sky",
		bgTop:    rgba{0.23, 0.65, 0.94, 1},
		bgBottom: rgba{0.07, 0.41, 0.78, 1},
		corner:   0.24,
		rx:       0.46,
		ry:       0.150,
		slot:     0.013,
	},
	{
		name:     "azure",
		bgTop:    rgba{0.18, 0.61, 0.92, 1},
		bgBottom: rgba{0.04, 0.37, 0.75, 1},
		corner:   0.26,
		diagonal: true,
		rx:       0.47,
		ry:       0.152,
		slot:     0.012,
	},
	{
		name:     "deep",
		bgTop:    rgba{0.06, 0.48, 0.88, 1},
		bgBottom: rgba{0.04, 0.30, 0.62, 1},
		corner:   0.24,
		rx:       0.38,
		ry:       0.120,
		slot:     0.012,
	},
	{
		name:     "flat",
		bgTop:    rgba{0.12, 0.55, 0.90, 1},
		bgBottom: rgba{0.10, 0.51, 0.85, 1},
		corner:   0.24,
		rx:       0.44,
		ry:       0.145,
		height:   0.66,
		slot:     0.012,
	},
	{
		name:     "bright",
		bgTop:    rgba{0.33, 0.73, 0.97, 1},
		bgBottom: rgba{0.11, 0.52, 0.86, 1},
		corner:   0.28,
		rx:       0.46,
		ry:       0.150,
		slot:     0.013,
	},
	{
		name:     "night",
		bgTop:    rgba{0.11, 0.44, 0.82, 1},
		bgBottom: rgba{0.03, 0.23, 0.47, 1},
		corner:   0.24,
		diagonal: true,
		rx:       0.44,
		ry:       0.142,
		slot:     0.012,
	},
}

func (v variant) background(x, y float64) rgba {
	t := y
	if v.diagonal {
		t = x*0.35 + y*0.65
	}
	return mix(v.bgTop, v.bgBottom, smoothstep(-0.9, 0.9, t))
}

func (v variant) shade(x, y float64) rgba {
	const half = 0.92
	alpha := 1 - smoothstep(-0.004, 0.004, roundedRectSDF(x, y, half, v.corner))
	if alpha <= 0 {
		return rgba{}
	}

	canvas := v.background(x, y)
	result := rgba{canvas.r, canvas.g, canvas.b, alpha}

	const cx = 0.0
	height := v.height
	if height == 0 {
		height = bodyHeight
	}
	// 按实际高度居中，避免拉长后整体下坠。
	top := -height / 2
	bottom := top + height
	white := rgba{0.98, 0.99, 1.0, 1}

	// 柱体。
	if math.Abs(x-cx) <= v.rx && y >= top && y <= bottom {
		result = white.over(result)
	}
	// 底部前缘。
	if y > bottom && ellipseDistance(x, y, cx, bottom, v.rx, v.ry) <= 1 {
		result = white.over(result)
	}
	// 顶面。
	if ellipseDistance(x, y, cx, top, v.rx, v.ry) <= 1 {
		result = white.over(result)
	}

	// 两条分层凹槽，用背景色切出，保持单色标记的扁平感。
	for _, ratio := range []float64{1.0 / 3.0, 2.0 / 3.0} {
		cy := top + height*ratio
		offset := (x - cx) / v.rx
		if math.Abs(offset) >= 1 {
			continue
		}
		arcY := cy + v.ry*math.Sqrt(1-offset*offset)
		if math.Abs(y-arcY) < v.slot {
			cut := v.background(x, y)
			result = rgba{cut.r, cut.g, cut.b, 1}.over(result)
		}
	}

	return result
}

func render(v variant) *image.NRGBA {
	img := image.NewNRGBA(image.Rect(0, 0, size, size))

	for py := 0; py < size; py++ {
		for px := 0; px < size; px++ {
			var sum rgba
			for sy := 0; sy < samples; sy++ {
				for sx := 0; sx < samples; sx++ {
					x := (float64(px)+(float64(sx)+0.5)/samples)/size*2 - 1
					y := (float64(py)+(float64(sy)+0.5)/samples)/size*2 - 1
					s := v.shade(x, y)
					// 预乘累加，最后还原，避免边缘出现黑边。
					sum.r += s.r * s.a
					sum.g += s.g * s.a
					sum.b += s.b * s.a
					sum.a += s.a
				}
			}
			count := float64(samples * samples)
			sum.r /= count
			sum.g /= count
			sum.b /= count
			sum.a /= count

			var r, g, b float64
			if sum.a > 0 {
				r, g, b = sum.r/sum.a, sum.g/sum.a, sum.b/sum.a
			}
			img.SetNRGBA(px, py, color.NRGBA{
				R: uint8(math.Round(clamp01(r) * 255)),
				G: uint8(math.Round(clamp01(g) * 255)),
				B: uint8(math.Round(clamp01(b) * 255)),
				A: uint8(math.Round(clamp01(sum.a) * 255)),
			})
		}
	}
	return img
}

func writeImage(img *image.NRGBA, path string) error {
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		return err
	}
	out, err := os.Create(path)
	if err != nil {
		return err
	}
	defer func() { _ = out.Close() }()
	return png.Encode(out, img)
}

func main() {
	all := flag.Bool("all", false, "生成全部变体")
	index := flag.Int("variant", 0, "变体序号，从 0 开始")
	out := flag.String("out", "build/appicon.png", "单张输出路径")
	flag.Parse()

	if *all {
		for i, v := range variants {
			path := fmt.Sprintf("build/icon-variants/v%d-%s.png", i+1, v.name)
			if err := writeImage(render(v), path); err != nil {
				fmt.Fprintln(os.Stderr, err)
				os.Exit(1)
			}
			fmt.Println("已生成", path)
		}
		return
	}

	if *index < 0 || *index >= len(variants) {
		fmt.Fprintf(os.Stderr, "变体序号应在 0 到 %d 之间\n", len(variants)-1)
		os.Exit(1)
	}
	if err := writeImage(render(variants[*index]), *out); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	fmt.Println("已生成", *out)
}

func clamp01(value float64) float64 {
	if value < 0 {
		return 0
	}
	if value > 1 {
		return 1
	}
	return value
}
