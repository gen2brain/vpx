package vp9

const (
	block4x4 = iota
	block4x8
	block8x4
	block8x8
	block8x16
	block16x8
	block16x16
	block16x32
	block32x16
	block32x32
	block32x64
	block64x32
	block64x64
	blockInvalid
)

const (
	partitionNone = iota
	partitionHorz
	partitionVert
	partitionSplit
)

const (
	tx4x4 = iota
	tx8x8
	tx16x16
	tx32x32
)

const (
	dctDct = iota
	adstDct
	dctAdst
	adstAdst
)

const (
	dcPred = iota
	vPred
	hPred
	d45Pred
	d135Pred
	d117Pred
	d153Pred
	d207Pred
	d63Pred
	tmPred
	nearestMV
	nearMV
	zeroMV
	newMV
)

const (
	refNone  = -1
	refIntra = 0
	refLast  = 1
	refGold  = 2
	refAlt   = 3
)

var bWidthLog2 = [13]uint8{0, 0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 4, 4}
var bHeightLog2 = [13]uint8{0, 1, 0, 1, 2, 1, 2, 3, 2, 3, 4, 3, 4}
var num4x4Wide = [13]uint8{1, 1, 2, 2, 2, 4, 4, 4, 8, 8, 8, 16, 16}
var num4x4High = [13]uint8{1, 2, 1, 2, 4, 2, 4, 8, 4, 8, 16, 8, 16}
var num8x8Wide = [13]uint8{1, 1, 1, 1, 1, 2, 2, 2, 4, 4, 4, 8, 8}
var num8x8High = [13]uint8{1, 1, 1, 1, 2, 1, 2, 4, 2, 4, 8, 4, 8}
var sizeGroup = [13]uint8{0, 0, 0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 3}
var maxTxSize = [13]uint8{0, 0, 0, 1, 1, 1, 2, 2, 2, 3, 3, 3, 3}
var txModeToBiggest = [5]uint8{0, 1, 2, 3, 3}

var partitionContextAbove = [13]uint8{15, 15, 14, 14, 14, 12, 12, 12, 8, 8, 8, 0, 0}
var partitionContextLeft = [13]uint8{15, 14, 15, 14, 12, 14, 12, 8, 12, 8, 0, 8, 0}

var intraModeToTxType = [10]uint8{dctDct, adstDct, dctAdst, dctDct, adstAdst, adstDct, dctAdst, dctAdst, adstDct, adstAdst}

var counterToContext = [19]uint8{2, 3, 4, 1, 3, 9, 0, 9, 9, 5, 5, 9, 5, 9, 9, 9, 9, 9, 6}

var idxNColumnToSubblock = [4][2]uint8{{1, 2}, {1, 3}, {3, 2}, {3, 3}}

var cat1Prob = []uint8{159}
var cat2Prob = []uint8{165, 145}
var cat3Prob = []uint8{173, 148, 140}
var cat4Prob = []uint8{176, 155, 140, 135}
var cat5Prob = []uint8{180, 157, 141, 134, 130}
