package vp9

import (
	"unsafe"

	"github.com/gen2brain/vpx/internal/boolcoder"
)

const (
	txMode4x4 = iota
	txMode8x8
	txMode16x16
	txMode32x32
	txModeSelect
)

const (
	refSingle = iota
	refCompound
	refSelect
)

var intraModeTree = []int8{
	-dcPred, 2,
	-tmPred, 4,
	-vPred, 6,
	8, 12,
	-hPred, 10,
	-d135Pred, -d117Pred,
	-d45Pred, 14,
	-d63Pred, 16,
	-d153Pred, -d207Pred,
}

var interModeTree = []int8{-(zeroMV - nearestMV), 2, -(nearestMV - nearestMV), 4, -(nearMV - nearestMV), -(newMV - nearestMV)}

var partitionTree = []int8{-partitionNone, 2, -partitionHorz, 4, -partitionVert, -partitionSplit}

var switchableInterpTree = []int8{-filterEightTap, 2, -filterEightTapSmooth, -filterEightTapSharp}

var segmentTree = []int8{2, 4, 6, 8, 10, 12, 0, -1, -2, -3, -4, -5, -6, -7}

var mvJointTree = []int8{-mvJointZero, 2, -mvJointHNZVZ, 4, -mvJointHZVNZ, -mvJointHNZVNZ}

var mvClassTree = []int8{
	0, 2, -1, 4, 6,
	8, -2, -3, 10, 12,
	-4, -5, -6, 14, 16,
	18, -7, -8, -9, -10,
}

var mvClass0Tree = []int8{0, -1}

var mvFPTree = []int8{0, 2, -1, 4, -2, -3}

const (
	mvJointZero = iota
	mvJointHNZVZ
	mvJointHZVNZ
	mvJointHNZVNZ
)

type mvComponentProbs struct {
	sign     uint8
	classes  [10]uint8
	class0   [1]uint8
	bits     [10]uint8
	class0FP [2][3]uint8
	fp       [3]uint8
	class0HP uint8
	hp       uint8
}

type mvProbs struct {
	joints [3]uint8
	comps  [2]mvComponentProbs
}

type frameContext struct {
	yMode        [4][9]uint8
	uvMode       [10][9]uint8
	partition    [16][3]uint8
	coef         [4][2][2][6][6][3]uint8
	switchInterp [4][2]uint8
	interMode    [7][3]uint8
	intraInter   [4]uint8
	compInter    [5]uint8
	singleRef    [5][2]uint8
	compRef      [5]uint8
	tx8          [2][1]uint8
	tx16         [2][2]uint8
	tx32         [2][3]uint8
	skip         [3]uint8
	mv           mvProbs
}

var defaultMVComponent = [2]mvComponentProbs{
	{
		sign:     128,
		classes:  [10]uint8{224, 144, 192, 168, 192, 176, 192, 198, 198, 245},
		class0:   [1]uint8{216},
		bits:     [10]uint8{136, 140, 148, 160, 176, 192, 224, 234, 234, 240},
		class0FP: [2][3]uint8{{128, 128, 64}, {96, 112, 64}},
		fp:       [3]uint8{64, 96, 64},
		class0HP: 160,
		hp:       128,
	},
	{
		sign:     128,
		classes:  [10]uint8{216, 128, 176, 160, 176, 176, 192, 198, 198, 208},
		class0:   [1]uint8{208},
		bits:     [10]uint8{136, 140, 148, 160, 176, 192, 224, 234, 234, 240},
		class0FP: [2][3]uint8{{128, 128, 64}, {96, 112, 64}},
		fp:       [3]uint8{64, 96, 64},
		class0HP: 160,
		hp:       128,
	},
}

func (fc *frameContext) setDefaults() {
	fc.yMode = defaultYModeProbs
	fc.uvMode = defaultUVModeProbs
	fc.partition = defaultPartitionProbs
	fc.coef = [4][2][2][6][6][3]uint8{defaultCoefProbs4x4, defaultCoefProbs8x8, defaultCoefProbs16x16, defaultCoefProbs32x32}
	fc.switchInterp = defaultSwitchableInterpProbs
	fc.interMode = defaultInterModeProbs
	fc.intraInter = defaultIntraInterProbs
	fc.compInter = defaultCompInterProbs
	fc.singleRef = defaultSingleRefProbs
	fc.compRef = defaultCompRefProbs
	fc.tx8 = [2][1]uint8{{100}, {66}}
	fc.tx16 = [2][2]uint8{{20, 152}, {15, 101}}
	fc.tx32 = [2][3]uint8{{3, 136, 37}, {5, 52, 13}}
	fc.skip = defaultSkipProbs
	fc.mv = mvProbs{joints: [3]uint8{32, 64, 96}, comps: defaultMVComponent}
}

type mvComponentCounts struct {
	sign     [2]uint32
	classes  [11]uint32
	class0   [2]uint32
	bits     [10][2]uint32
	class0FP [2][4]uint32
	fp       [4]uint32
	class0HP [2]uint32
	hp       [2]uint32
}

type frameCounts struct {
	yMode        [4][10]uint32
	uvMode       [10][10]uint32
	partition    [16][4]uint32
	coef         [4][2][2][6][6][4]uint32
	eobBranch    [4][2][2][6][6]uint32
	switchInterp [4][3]uint32
	interMode    [7][4]uint32
	intraInter   [4][2]uint32
	compInter    [5][2]uint32
	singleRef    [5][2][2]uint32
	compRef      [5][2]uint32
	tx8          [2][2]uint32
	tx16         [2][3]uint32
	tx32         [2][4]uint32
	skip         [3][2]uint32
	mvJoints     [4]uint32
	mvComps      [2]mvComponentCounts
}

func (c *frameCounts) add(o *frameCounts) {
	n := int(unsafe.Sizeof(*c) / 4)
	a := unsafe.Slice((*uint32)(unsafe.Pointer(c)), n)
	b := unsafe.Slice((*uint32)(unsafe.Pointer(o)), n)
	for i := range a {
		a[i] += b[i]
	}
}

func invRecenterNonneg(v, m int) int {
	if v > 2*m {
		return v
	}
	if v&1 != 0 {
		return m - ((v + 1) >> 1)
	}

	return m + (v >> 1)
}

func invRemapProb(v, m int) uint8 {
	v = int(invMapTable[min(v, len(invMapTable)-1)])
	m--
	if m<<1 <= 255 {
		return uint8(1 + invRecenterNonneg(v, m))
	}

	return uint8(255 - invRecenterNonneg(v, 254-m))
}

func decodeTermSubexp(r *boolcoder.Decoder) int {
	if !r.Flag() {
		return int(r.Literal(4))
	}
	if !r.Flag() {
		return int(r.Literal(4)) + 16
	}
	if !r.Flag() {
		return int(r.Literal(5)) + 32
	}
	v := int(r.Literal(7))
	if v < 65 {
		return v + 64
	}

	return (v << 1) - 1 + int(r.Literal(1))
}

func diffUpdateProb(r *boolcoder.Decoder, p *uint8) {
	if r.Bit(252) != 0 {
		*p = invRemapProb(decodeTermSubexp(r), int(*p))
	}
}

func updateMVProb(r *boolcoder.Decoder, p *uint8) {
	if r.Bit(252) != 0 {
		*p = uint8(r.Literal(7)<<1 | 1)
	}
}

func getProb(num, den uint32) uint8 {
	p := int((uint64(num)*256 + uint64(den>>1)) / uint64(den))

	return uint8(min(max(p, 1), 255))
}

func getBinaryProb(n0, n1 uint32) uint8 {
	den := n0 + n1
	if den == 0 {
		return 128
	}

	return getProb(n0, den)
}

func weightedProb(p1, p2, factor int) uint8 {
	return uint8((p1*(256-factor) + p2*factor + 128) >> 8)
}

func mergeProbs(pre uint8, ct [2]uint32, countSat, maxUpdate uint32) uint8 {
	prob := getBinaryProb(ct[0], ct[1])
	count := min(ct[0]+ct[1], countSat)
	factor := maxUpdate * count / countSat

	return weightedProb(int(pre), int(prob), int(factor))
}

var countToUpdateFactor = [21]int{0, 6, 12, 19, 25, 32, 38, 44, 51, 57, 64, 70, 76, 83, 89, 96, 102, 108, 115, 121, 128}

func modeMVMergeProbs(pre uint8, ct [2]uint32) uint8 {
	den := ct[0] + ct[1]
	if den == 0 {
		return pre
	}

	return weightedProb(int(pre), int(getProb(ct[0], den)), countToUpdateFactor[min(den, 20)])
}

func treeMergeProbs(tree []int8, pre []uint8, counts []uint32, probs []uint8) {
	treeMerge(0, tree, pre, counts, probs)
}

func treeMerge(i int, tree []int8, pre []uint8, counts []uint32, probs []uint8) uint32 {
	var ct [2]uint32
	for k := range 2 {
		if l := int(tree[i+k]); l <= 0 {
			ct[k] = counts[-l]
		} else {
			ct[k] = treeMerge(l, tree, pre, counts, probs)
		}
	}
	probs[i>>1] = modeMVMergeProbs(pre[i>>1], ct)

	return ct[0] + ct[1]
}

func adaptCoefProbs(fc, pre *frameContext, c *frameCounts, intra, afterKey bool) {
	update := uint32(112)
	if !intra && afterKey {
		update = 128
	}
	for t := range 4 {
		for i := range 2 {
			for j := range 2 {
				for k := range 6 {
					n := 6
					if k == 0 {
						n = 3
					}
					for l := range n {
						cc := &c.coef[t][i][j][k][l]
						neob := cc[3]
						branch := [3][2]uint32{
							{neob, c.eobBranch[t][i][j][k][l] - neob},
							{cc[0], cc[1] + cc[2]},
							{cc[1], cc[2]},
						}
						for m := range 3 {
							fc.coef[t][i][j][k][l][m] = mergeProbs(pre.coef[t][i][j][k][l][m], branch[m], 24, update)
						}
					}
				}
			}
		}
	}
}

func adaptModeProbs(fc, pre *frameContext, c *frameCounts, interp, txMode int) {
	for i := range fc.intraInter {
		fc.intraInter[i] = modeMVMergeProbs(pre.intraInter[i], c.intraInter[i])
	}
	for i := range fc.compInter {
		fc.compInter[i] = modeMVMergeProbs(pre.compInter[i], c.compInter[i])
	}
	for i := range fc.compRef {
		fc.compRef[i] = modeMVMergeProbs(pre.compRef[i], c.compRef[i])
	}
	for i := range fc.singleRef {
		for j := range 2 {
			fc.singleRef[i][j] = modeMVMergeProbs(pre.singleRef[i][j], c.singleRef[i][j])
		}
	}
	for i := range fc.interMode {
		treeMergeProbs(interModeTree, pre.interMode[i][:], c.interMode[i][:], fc.interMode[i][:])
	}
	for i := range fc.yMode {
		treeMergeProbs(intraModeTree, pre.yMode[i][:], c.yMode[i][:], fc.yMode[i][:])
	}
	for i := range fc.uvMode {
		treeMergeProbs(intraModeTree, pre.uvMode[i][:], c.uvMode[i][:], fc.uvMode[i][:])
	}
	for i := range fc.partition {
		treeMergeProbs(partitionTree, pre.partition[i][:], c.partition[i][:], fc.partition[i][:])
	}
	if interp == filterSwitchable {
		for i := range fc.switchInterp {
			treeMergeProbs(switchableInterpTree, pre.switchInterp[i][:], c.switchInterp[i][:], fc.switchInterp[i][:])
		}
	}
	if txMode == txModeSelect {
		for i := range 2 {
			t8 := &c.tx8[i]
			fc.tx8[i][0] = modeMVMergeProbs(pre.tx8[i][0], [2]uint32{t8[0], t8[1]})
			t16 := &c.tx16[i]
			fc.tx16[i][0] = modeMVMergeProbs(pre.tx16[i][0], [2]uint32{t16[0], t16[1] + t16[2]})
			fc.tx16[i][1] = modeMVMergeProbs(pre.tx16[i][1], [2]uint32{t16[1], t16[2]})
			t32 := &c.tx32[i]
			fc.tx32[i][0] = modeMVMergeProbs(pre.tx32[i][0], [2]uint32{t32[0], t32[1] + t32[2] + t32[3]})
			fc.tx32[i][1] = modeMVMergeProbs(pre.tx32[i][1], [2]uint32{t32[1], t32[2] + t32[3]})
			fc.tx32[i][2] = modeMVMergeProbs(pre.tx32[i][2], [2]uint32{t32[2], t32[3]})
		}
	}
	for i := range fc.skip {
		fc.skip[i] = modeMVMergeProbs(pre.skip[i], c.skip[i])
	}
}

func adaptMVProbs(fc, pre *frameContext, c *frameCounts, allowHP bool) {
	treeMergeProbs(mvJointTree, pre.mv.joints[:], c.mvJoints[:], fc.mv.joints[:])
	for i := range 2 {
		comp, pc, cc := &fc.mv.comps[i], &pre.mv.comps[i], &c.mvComps[i]
		comp.sign = modeMVMergeProbs(pc.sign, cc.sign)
		treeMergeProbs(mvClassTree, pc.classes[:], cc.classes[:], comp.classes[:])
		treeMergeProbs(mvClass0Tree, pc.class0[:], cc.class0[:], comp.class0[:])
		for j := range comp.bits {
			comp.bits[j] = modeMVMergeProbs(pc.bits[j], cc.bits[j])
		}
		for j := range 2 {
			treeMergeProbs(mvFPTree, pc.class0FP[j][:], cc.class0FP[j][:], comp.class0FP[j][:])
		}
		treeMergeProbs(mvFPTree, pc.fp[:], cc.fp[:], comp.fp[:])
		if allowHP {
			comp.class0HP = modeMVMergeProbs(pc.class0HP, cc.class0HP)
			comp.hp = modeMVMergeProbs(pc.hp, cc.hp)
		}
	}
}
