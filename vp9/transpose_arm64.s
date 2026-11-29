//go:build arm64 && !noasm

#include "textflag.h"

#define TRN1(size, m, n, d) WORD $(0x0E002800 | ((size) << 22) | ((m) << 16) | ((n) << 5) | (d))
#define TRN2(size, m, n, d) WORD $(0x0E006800 | ((size) << 22) | ((m) << 16) | ((n) << 5) | (d))

// func tr8x8NEON(dst *byte, dStride int, src *byte, sStride int)
TEXT ·tr8x8NEON(SB), NOSPLIT, $0-32
	MOVD dst+0(FP), R0
	MOVD dStride+8(FP), R1
	MOVD src+16(FP), R2
	MOVD sStride+24(FP), R3

	VLD1 (R2), [V0.B8]
	ADD  R3, R2
	VLD1 (R2), [V1.B8]
	ADD  R3, R2
	VLD1 (R2), [V2.B8]
	ADD  R3, R2
	VLD1 (R2), [V3.B8]
	ADD  R3, R2
	VLD1 (R2), [V4.B8]
	ADD  R3, R2
	VLD1 (R2), [V5.B8]
	ADD  R3, R2
	VLD1 (R2), [V6.B8]
	ADD  R3, R2
	VLD1 (R2), [V7.B8]

	TRN1(0, 1, 0, 16)
	TRN2(0, 1, 0, 17)
	TRN1(0, 3, 2, 18)
	TRN2(0, 3, 2, 19)
	TRN1(0, 5, 4, 20)
	TRN2(0, 5, 4, 21)
	TRN1(0, 7, 6, 22)
	TRN2(0, 7, 6, 23)

	TRN1(1, 18, 16, 24)
	TRN2(1, 18, 16, 25)
	TRN1(1, 19, 17, 26)
	TRN2(1, 19, 17, 27)
	TRN1(1, 22, 20, 28)
	TRN2(1, 22, 20, 29)
	TRN1(1, 23, 21, 30)
	TRN2(1, 23, 21, 31)

	TRN1(2, 28, 24, 0)
	TRN1(2, 30, 26, 1)
	TRN1(2, 29, 25, 2)
	TRN1(2, 31, 27, 3)
	TRN2(2, 28, 24, 4)
	TRN2(2, 30, 26, 5)
	TRN2(2, 29, 25, 6)
	TRN2(2, 31, 27, 7)

	VST1 [V0.B8], (R0)
	ADD  R1, R0
	VST1 [V1.B8], (R0)
	ADD  R1, R0
	VST1 [V2.B8], (R0)
	ADD  R1, R0
	VST1 [V3.B8], (R0)
	ADD  R1, R0
	VST1 [V4.B8], (R0)
	ADD  R1, R0
	VST1 [V5.B8], (R0)
	ADD  R1, R0
	VST1 [V6.B8], (R0)
	ADD  R1, R0
	VST1 [V7.B8], (R0)
	RET

#define TRN1Q(size, m, n, d) WORD $(0x4E002800 | ((size) << 22) | ((m) << 16) | ((n) << 5) | (d))
#define TRN2Q(size, m, n, d) WORD $(0x4E006800 | ((size) << 22) | ((m) << 16) | ((n) << 5) | (d))

// func tr8x8wNEON(dst *uint16, dStride int, src *uint16, sStride int)
TEXT ·tr8x8wNEON(SB), NOSPLIT, $0-32
	MOVD dst+0(FP), R0
	MOVD dStride+8(FP), R1
	LSL  $1, R1
	MOVD src+16(FP), R2
	MOVD sStride+24(FP), R3
	LSL  $1, R3

	VLD1 (R2), [V0.H8]
	ADD  R3, R2
	VLD1 (R2), [V1.H8]
	ADD  R3, R2
	VLD1 (R2), [V2.H8]
	ADD  R3, R2
	VLD1 (R2), [V3.H8]
	ADD  R3, R2
	VLD1 (R2), [V4.H8]
	ADD  R3, R2
	VLD1 (R2), [V5.H8]
	ADD  R3, R2
	VLD1 (R2), [V6.H8]
	ADD  R3, R2
	VLD1 (R2), [V7.H8]

	TRN1Q(1, 1, 0, 16)
	TRN2Q(1, 1, 0, 17)
	TRN1Q(1, 3, 2, 18)
	TRN2Q(1, 3, 2, 19)
	TRN1Q(1, 5, 4, 20)
	TRN2Q(1, 5, 4, 21)
	TRN1Q(1, 7, 6, 22)
	TRN2Q(1, 7, 6, 23)

	TRN1Q(2, 18, 16, 24)
	TRN2Q(2, 18, 16, 25)
	TRN1Q(2, 19, 17, 26)
	TRN2Q(2, 19, 17, 27)
	TRN1Q(2, 22, 20, 28)
	TRN2Q(2, 22, 20, 29)
	TRN1Q(2, 23, 21, 30)
	TRN2Q(2, 23, 21, 31)

	TRN1Q(3, 28, 24, 0)
	TRN1Q(3, 30, 26, 1)
	TRN1Q(3, 29, 25, 2)
	TRN1Q(3, 31, 27, 3)
	TRN2Q(3, 28, 24, 4)
	TRN2Q(3, 30, 26, 5)
	TRN2Q(3, 29, 25, 6)
	TRN2Q(3, 31, 27, 7)

	VST1 [V0.H8], (R0)
	ADD  R1, R0
	VST1 [V1.H8], (R0)
	ADD  R1, R0
	VST1 [V2.H8], (R0)
	ADD  R1, R0
	VST1 [V3.H8], (R0)
	ADD  R1, R0
	VST1 [V4.H8], (R0)
	ADD  R1, R0
	VST1 [V5.H8], (R0)
	ADD  R1, R0
	VST1 [V6.H8], (R0)
	ADD  R1, R0
	VST1 [V7.H8], (R0)
	RET
