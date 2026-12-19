package vp8

const (
	trellisDeltas  = 2
	trellisDead    = int64(1) << 55
	trellisDistMul = 256
)

var trellisWeights = [16]int64{
	30, 27, 19, 11,
	27, 24, 17, 10,
	19, 17, 12, 8,
	11, 10, 8, 6,
}

type trellisNode struct {
	prev  int8
	sign  bool
	level int32
}

type trellisState struct {
	score int64
	ctx   int
}

func levelCost(p *[numProbas]uint8, ctx, level int) int {
	cost := 0

	if ctx > 0 {
		cost += probCost(p[0], 1)
	}

	if level == 0 {
		return cost + probCost(p[1], 0)
	}

	cost += probCost(p[1], 1) + 256

	if level == 1 {
		return cost + probCost(p[2], 0)
	}

	return cost + probCost(p[2], 1) + largeValueCost(p, int32(level))
}

func (e *mbEncoder) trellisQuantize(in, out []int16, mtx *qmatrix, ty, ctx0, first, lambda int) int {
	return trellisQuantizeCosts(&e.frame.costs.ptr[ty], in, out, mtx, ctx0, first, lambda)
}

func trellisQuantizeCosts(bands *[17]*[numCtx]ctxCosts, in, out []int16, mtx *qmatrix, ctx0, first, lambda int) int {
	var (
		nodes [16][trellisDeltas]trellisNode
		state [2][trellisDeltas]trellisState
	)

	cur, prev := 0, 1

	thresh := int32(mtx.q[1]) * int32(mtx.q[1]) / 4
	last := first - 1

	for n := 15; n >= first; n-- {
		if v := int32(in[zigzag[n]]); v*v > thresh {
			last = n

			break
		}
	}

	if last < 15 {
		last++
	}

	c0 := &bands[first][ctx0]
	bestScore := int64(c0.eob) * int64(lambda)
	bestLast, bestLevel := -1, 0

	entry := 0
	if ctx0 == 0 {
		entry = int(c0.notEob)
	}

	state[cur][0] = trellisState{score: int64(entry) * int64(lambda), ctx: ctx0}
	state[cur][1].score = trellisDead

	for n := first; n <= last; n++ {
		j := zigzag[n]

		v := int32(in[j])

		sign := v < 0
		if sign {
			v = -v
		}

		coeff := uint32(v) + mtx.sharpen[j]
		scaled := coeff * mtx.iq[j]

		level0 := int32(min(scaled>>qfix, maxLevel))
		levelMax := int32(min((scaled+1<<(qfix-1))>>qfix, maxLevel))

		cur, prev = prev, cur
		bandN := bands[n]

		for m := range trellisDeltas {
			level := level0 + int32(m)

			ctx := min(int(level), 2)
			state[cur][m].ctx = ctx

			if level > levelMax {
				state[cur][m].score = trellisDead

				continue
			}

			err := int64(coeff) - int64(level)*int64(mtx.q[j])
			delta := trellisWeights[j] * (err*err - int64(coeff)*int64(coeff))

			score := trellisDead
			from := 0
			for p, st := range state[prev] {
				if st.score >= trellisDead {
					continue
				}
				cc := &bandN[st.ctx]
				var cost int
				if level < int32(len(cc.small)) {
					cost = int(cc.small[level])
				} else {
					cost = int(cc.lvl[levelCat[level]]) + int(levelTailCost[level])
					if st.ctx != 0 {
						cost += int(cc.notEob)
					}
				}
				if s := st.score + int64(cost)*int64(lambda); s < score {
					score, from = s, p
				}
			}
			score += trellisDistMul * delta

			nodes[n][m] = trellisNode{prev: int8(from), sign: sign, level: level}
			state[cur][m].score = score

			if level == 0 || score >= bestScore {
				continue
			}

			end := int64(0)
			if n < 15 {
				end = int64(bands[n+1][ctx].eob) * int64(lambda)
			}

			if s := score + end; s < bestScore {
				bestScore = s
				bestLast, bestLevel = n, m
			}
		}
	}

	clear(in[first:16])
	clear(out[first:16])

	if bestLast < 0 {
		return 0
	}

	node := bestLevel

	for n := bestLast; n >= first; n-- {
		nd := &nodes[n][node]

		level := nd.level
		if nd.sign {
			level = -level
		}

		out[n] = int16(level)
		in[zigzag[n]] = int16(level * int32(mtx.q[zigzag[n]]))

		node = int(nd.prev)
	}

	return bestLast + 1
}
