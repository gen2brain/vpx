//go:build arm64 && !noasm

#include "textflag.h"

#define SMLALS(m, n, d)  WORD $(0x0E608000 | ((m) << 16) | ((n) << 5) | (d))
#define SMLALS2(m, n, d) WORD $(0x4E608000 | ((m) << 16) | ((n) << 5) | (d))

// func sseNEON(a, b *byte, size int) int
TEXT ·sseNEON(SB), NOSPLIT, $0-32
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	MOVD size+16(FP), R2

	VMOVI $0, V0.B16
	MOVD  R2, R3

	CMP $16, R2
	BEQ loop16
	CMP $8, R2
	BEQ loop8

	// Four 4-byte rows. Scalar vector loads avoid the read-modify-write
	// dependency of loading each pixel row into a single lane.
	FMOVS 0(R0), F1
	FMOVS 32(R0), F2
	FMOVS 64(R0), F3
	FMOVS 96(R0), F4
	FMOVS 0(R1), F5
	FMOVS 32(R1), F6
	FMOVS 64(R1), F7
	FMOVS 96(R1), F8
	VZIP1 V2.S2, V1.S2, V1.S2
	VZIP1 V4.S2, V3.S2, V3.S2
	VZIP1 V6.S2, V5.S2, V5.S2
	VZIP1 V8.S2, V7.S2, V7.S2
	VUXTL V1.B8, V1.H8
	VUXTL V3.B8, V3.H8
	VUXTL V5.B8, V5.H8
	VUXTL V7.B8, V7.H8
	VSUB V5.H8, V1.H8, V1.H8
	VSUB V7.H8, V3.H8, V3.H8
	SMLALS(1, 1, 0)
	SMLALS2(1, 1, 0)
	SMLALS(3, 3, 0)
	SMLALS2(3, 3, 0)
	B done

loop8:
	VLD1  (R0), [V1.D1]
	VLD1  (R1), [V2.D1]
	VUXTL V1.B8, V1.H8
	VUXTL V2.B8, V2.H8
	VSUB  V2.H8, V1.H8, V3.H8
	SMLALS(3, 3, 0)
	SMLALS2(3, 3, 0)
	ADD   $32, R0
	ADD   $32, R1
	SUB   $1, R3
	CBNZ  R3, loop8
	B     done

loop16:
	VLD1   (R0), [V1.B16]
	VLD1   (R1), [V2.B16]
	VUXTL  V1.B8, V4.H8
	VUXTL  V2.B8, V5.H8
	VUXTL2 V1.B16, V6.H8
	VUXTL2 V2.B16, V7.H8
	VSUB   V5.H8, V4.H8, V3.H8
	SMLALS(3, 3, 0)
	SMLALS2(3, 3, 0)
	VSUB   V7.H8, V6.H8, V3.H8
	SMLALS(3, 3, 0)
	SMLALS2(3, 3, 0)
	ADD    $32, R0
	ADD    $32, R1
	SUB    $1, R3
	CBNZ   R3, loop16

done:
	VADDV V0.S4, V1
	VMOV  V1.S[0], R4
	MOVD  R4, ret+24(FP)
	RET

#define SSHRS(k, n, d) WORD $(0x4F000400 | ((64 - (k)) << 16) | ((n) << 5) | (d))
#define SSHRH(k, n, d) WORD $(0x0F000400 | ((32 - (k)) << 16) | ((n) << 5) | (d))
#define XTNH(n, d)     WORD $(0x0E612800 | ((n) << 5) | (d))
#define SMULLS(m, n, d) WORD $(0x0E60C000 | ((m) << 16) | ((n) << 5) | (d))

#define TRANSPOSE4(a, b, c, d, t0, t1, t2, t3) \
	VTRN1 b.H4, a.H4, t0.H4 \
	VTRN2 b.H4, a.H4, t1.H4 \
	VTRN1 d.H4, c.H4, t2.H4 \
	VTRN2 d.H4, c.H4, t3.H4 \
	VTRN1 t2.S2, t0.S2, a.S2 \
	VTRN2 t2.S2, t0.S2, c.S2 \
	VTRN1 t3.S2, t1.S2, b.S2 \
	VTRN2 t3.S2, t1.S2, d.S2

// func fTransformNEON(src, ref *byte, out *int16)
TEXT ·fTransformNEON(SB), NOSPLIT, $0-24
	MOVD src+0(FP), R0
	MOVD ref+8(FP), R1
	MOVD out+16(FP), R2

	FMOVS 0(R0), F0
	FMOVS 32(R0), F1
	FMOVS 64(R0), F2
	FMOVS 96(R0), F3
	FMOVS 0(R1), F4
	FMOVS 32(R1), F5
	FMOVS 64(R1), F6
	FMOVS 96(R1), F7

	VUXTL V0.B8, V0.H8
	VUXTL V1.B8, V1.H8
	VUXTL V2.B8, V2.H8
	VUXTL V3.B8, V3.H8
	VUXTL V4.B8, V4.H8
	VUXTL V5.B8, V5.H8
	VUXTL V6.B8, V6.H8
	VUXTL V7.B8, V7.H8

	VSUB V4.H4, V0.H4, V0.H4
	VSUB V5.H4, V1.H4, V1.H4
	VSUB V6.H4, V2.H4, V2.H4
	VSUB V7.H4, V3.H4, V3.H4

	TRANSPOSE4(V0, V1, V2, V3, V16, V17, V18, V19)

	VADD V3.H4, V0.H4, V16.H4
	VADD V2.H4, V1.H4, V17.H4
	VSUB V2.H4, V1.H4, V18.H4
	VSUB V3.H4, V0.H4, V19.H4

	VADD V17.H4, V16.H4, V20.H4
	VSHL $3, V20.H4, V20.H4
	VSUB V17.H4, V16.H4, V22.H4
	VSHL $3, V22.H4, V22.H4

	MOVD $2217, R4
	VDUP R4, V28.H4
	MOVD $5352, R4
	VDUP R4, V29.H4
	MOVD $1812, R4
	VDUP R4, V30.S4
	MOVD $937, R4
	VDUP R4, V31.S4

	SMULLS(28, 18, 24)
	SMULLS(29, 19, 25)
	VADD V25.S4, V24.S4, V24.S4
	VADD V30.S4, V24.S4, V24.S4
	SSHRS(9, 24, 24)
	XTNH(24, 21)

	SMULLS(28, 19, 24)
	SMULLS(29, 18, 25)
	VSUB V25.S4, V24.S4, V24.S4
	VADD V31.S4, V24.S4, V24.S4
	SSHRS(9, 24, 24)
	XTNH(24, 23)

	TRANSPOSE4(V20, V21, V22, V23, V16, V17, V18, V19)

	VADD V23.H4, V20.H4, V16.H4
	VADD V22.H4, V21.H4, V17.H4
	VSUB V22.H4, V21.H4, V18.H4
	VSUB V23.H4, V20.H4, V19.H4

	MOVD $7, R4
	VDUP R4, V26.H4

	VADD V26.H4, V16.H4, V27.H4
	VADD V17.H4, V27.H4, V0.H4
	SSHRH(4, 0, 0)
	VSUB V17.H4, V27.H4, V2.H4
	SSHRH(4, 2, 2)

	MOVD $12000, R4
	VDUP R4, V30.S4
	MOVD $51000, R4
	VDUP R4, V31.S4

	SMULLS(28, 18, 24)
	SMULLS(29, 19, 25)
	VADD V25.S4, V24.S4, V24.S4
	VADD V30.S4, V24.S4, V24.S4
	SSHRS(16, 24, 24)
	XTNH(24, 1)

	VMOVI $0, V26.B16
	VCMEQ V26.H4, V19.H4, V27.H4
	MOVD $1, R4
	VDUP R4, V26.H4
	VADD  V26.H4, V1.H4, V1.H4
	VADD  V27.H4, V1.H4, V1.H4

	SMULLS(28, 19, 24)
	SMULLS(29, 18, 25)
	VSUB V25.S4, V24.S4, V24.S4
	VADD V31.S4, V24.S4, V24.S4
	SSHRS(16, 24, 24)
	XTNH(24, 3)

	VZIP1 V1.D2, V0.D2, V0.D2
	VZIP1 V3.D2, V2.D2, V1.D2
	VST1 [V0.H8, V1.H8], (R2)
	RET

#define UMULLS(m, n, d)  WORD $(0x2E60C000 | ((m) << 16) | ((n) << 5) | (d))
#define UMULLS2(m, n, d) WORD $(0x6E60C000 | ((m) << 16) | ((n) << 5) | (d))
#define MULHH(m, n, d)   WORD $(0x4E609C00 | ((m) << 16) | ((n) << 5) | (d))

#define QHALF(inoff, moff, bias0, bias1) \
	VLD1  (R4), [V0.H8]              \
	SSHRH8(15, 0, 1)                 \
	VEOR  V1.B16, V0.B16, V0.B16     \
	VSUB  V1.H8, V0.H8, V0.H8        \
	VLD1  (R5), [V2.H8]              \
	VADD  V2.H8, V0.H8, V0.H8        \
	VLD1  (R6), [V3.H8]              \
	UMULLS(3, 0, 4)                  \
	UMULLS2(3, 0, 6)                 \
	VLD1  (R7), [V8.S4]              \
	VLD1  (R8), [V9.S4]              \
	VADD  V8.S4, V4.S4, V4.S4        \
	VADD  V9.S4, V6.S4, V6.S4        \
	VUSHR $17, V4.S4, V4.S4          \
	VUSHR $17, V6.S4, V6.S4          \
	VUZP1 V6.H8, V4.H8, V10.H8       \
	VUMIN V11.H8, V10.H8, V10.H8     \
	VLD1  (R9), [V12.H8]             \
	MULHH(12, 10, 13)                \
	VEOR  V1.B16, V10.B16, V10.B16   \
	VSUB  V1.H8, V10.H8, V10.H8      \
	VEOR  V1.B16, V13.B16, V13.B16   \
	VSUB  V1.H8, V13.H8, V13.H8      \
	VST1  [V10.H8], (R10)            \
	VST1  [V13.H8], (R4)

#define SSHRH8(k, n, d) WORD $(0x4F000400 | ((32 - (k)) << 16) | ((n) << 5) | (d))

// func quantizeNEON(in, out *int16, m *qmatrix)
TEXT ·quantizeNEON(SB), NOSPLIT, $0-24
	MOVD in+0(FP), R0
	MOVD out+8(FP), R1
	MOVD m+16(FP), R2

	MOVD $2047, R3
	VDUP R3, V11.H8

	MOVD R0, R4
	ADD  $384, R2, R5
	ADD  $352, R2, R6
	ADD  $128, R2, R7
	ADD  $144, R2, R8
	ADD  $320, R2, R9
	MOVD R1, R10

	QHALF(0, 0, 128, 144)

	ADD $16, R0, R4
	ADD $400, R2, R5
	ADD $368, R2, R6
	ADD $160, R2, R7
	ADD $176, R2, R8
	ADD $336, R2, R9
	ADD $16, R1, R10

	QHALF(16, 16, 160, 176)
	RET

// Zigzag byte indices for 2-register VTBL ([V14.B16, V15.B16]) and lane indices 1..16.
DATA qzzTables<>+0(SB)/8, $0x1110090803020100
DATA qzzTables<>+8(SB)/8, $0x0d0c070605040b0a
DATA qzzTables<>+16(SB)/8, $0x15141b1a19181312
DATA qzzTables<>+24(SB)/8, $0x1f1e1d1c17160f0e
DATA qzzTables<>+32(SB)/8, $0x0004000300020001
DATA qzzTables<>+40(SB)/8, $0x0008000700060005
DATA qzzTables<>+48(SB)/8, $0x000c000b000a0009
DATA qzzTables<>+56(SB)/8, $0x0010000f000e000d
GLOBL qzzTables<>(SB), RODATA|NOPTR, $64

#define TBL2(n, m, d)   WORD $(0x4E002000 | ((m) << 16) | ((n) << 5) | (d))
#define UMAXH(m, n, d)  WORD $(0x6E606400 | ((m) << 16) | ((n) << 5) | (d))
#define UMAXVH(n, d)    WORD $(0x6E70A800 | ((n) << 5) | (d))

// func quantizeZigzagNEON(in, out *int16, m *qmatrix, first int) int
TEXT ·quantizeZigzagNEON(SB), NOSPLIT, $0-40
	MOVD in+0(FP), R0
	MOVD out+8(FP), R1
	MOVD m+16(FP), R2
	MOVD first+24(FP), R12

	MOVH (R0), R11

	MOVD $2047, R3
	VDUP R3, V11.H8

	// First 8 elements -> V14
	MOVD R0, R4
	ADD  $384, R2, R5
	ADD  $352, R2, R6
	ADD  $128, R2, R7
	ADD  $144, R2, R8
	ADD  $320, R2, R9

	VLD1  (R4), [V0.H8]
	SSHRH8(15, 0, 1)
	VEOR  V1.B16, V0.B16, V0.B16
	VSUB  V1.H8, V0.H8, V0.H8
	VLD1  (R5), [V2.H8]
	VADD  V2.H8, V0.H8, V0.H8
	VLD1  (R6), [V3.H8]
	UMULLS(3, 0, 4)
	UMULLS2(3, 0, 6)
	VLD1  (R7), [V8.S4]
	VLD1  (R8), [V9.S4]
	VADD  V8.S4, V4.S4, V4.S4
	VADD  V9.S4, V6.S4, V6.S4
	VUSHR $17, V4.S4, V4.S4
	VUSHR $17, V6.S4, V6.S4
	VUZP1 V6.H8, V4.H8, V14.H8
	VUMIN V11.H8, V14.H8, V14.H8
	VLD1  (R9), [V12.H8]
	MULHH(12, 14, 13)
	VEOR  V1.B16, V14.B16, V14.B16
	VSUB  V1.H8, V14.H8, V14.H8
	VEOR  V1.B16, V13.B16, V13.B16
	VSUB  V1.H8, V13.H8, V13.H8
	VST1  [V13.H8], (R4)

	CBZ  R12, skipdc
	MOVH R11, (R0)
skipdc:

	// Second 8 elements -> V15
	ADD $16, R0, R4
	ADD $400, R2, R5
	ADD $368, R2, R6
	ADD $160, R2, R7
	ADD $176, R2, R8
	ADD $336, R2, R9

	VLD1  (R4), [V0.H8]
	SSHRH8(15, 0, 1)
	VEOR  V1.B16, V0.B16, V0.B16
	VSUB  V1.H8, V0.H8, V0.H8
	VLD1  (R5), [V2.H8]
	VADD  V2.H8, V0.H8, V0.H8
	VLD1  (R6), [V3.H8]
	UMULLS(3, 0, 4)
	UMULLS2(3, 0, 6)
	VLD1  (R7), [V8.S4]
	VLD1  (R8), [V9.S4]
	VADD  V8.S4, V4.S4, V4.S4
	VADD  V9.S4, V6.S4, V6.S4
	VUSHR $17, V4.S4, V4.S4
	VUSHR $17, V6.S4, V6.S4
	VUZP1 V6.H8, V4.H8, V15.H8
	VUMIN V11.H8, V15.H8, V15.H8
	VLD1  (R9), [V12.H8]
	MULHH(12, 15, 13)
	VEOR  V1.B16, V15.B16, V15.B16
	VSUB  V1.H8, V15.H8, V15.H8
	VEOR  V1.B16, V13.B16, V13.B16
	VSUB  V1.H8, V13.H8, V13.H8
	VST1  [V13.H8], (R4)

	// Zigzag permute [V14, V15] -> [V20, V21] and find max non-zero index + 1.
	MOVD $qzzTables<>(SB), R10
	VLD1 (R10), [V16.B16, V17.B16, V18.B16, V19.B16]

	TBL2(14, 16, 20)
	TBL2(14, 17, 21)

	VST1 [V20.H8, V21.H8], (R1)

	VMOVI $0, V22.B16
	VCMEQ V22.H8, V20.H8, V23.H8
	VCMEQ V22.H8, V21.H8, V24.H8
	VBIC  V23.B16, V18.B16, V23.B16
	VBIC  V24.B16, V19.B16, V24.B16
	UMAXH(24, 23, 23)
	UMAXVH(23, 23)
	VMOV  V23.H[0], R4

	CMP  R12, R4
	CSEL GT, R4, R12, R4
	MOVD R4, ret+32(FP)
	RET

// func replayTokensStep(buf *uint16, n int, proba, shift, norm *uint8, state *[3]uint64) int
TEXT ·replayTokensStep(SB), NOSPLIT, $0-56
	MOVD buf+0(FP), R0
	MOVD n+8(FP), R1
	MOVD proba+16(FP), R2
	MOVD shift+24(FP), R3
	MOVD norm+32(FP), R4
	MOVD state+40(FP), R5

	MOVD 0(R5), R6   // value (uint64)
	MOVD 8(R5), R7   // rng (uint32)
	MOVD 16(R5), R8  // nbBits (int64)
	MOVD $0, R9      // consumed

loop:
	CMP  R1, R9
	BGE  done

	MOVHU.P 2(R0), R10        // tk
	AND     $0x7ff, R10, R11  // idx = tk & 0x7ff
	MOVBU   (R2)(R11), R11    // prob = proba[idx]
	MUL     R11, R7, R12      // rng * prob
	LSR     $8, R12, R12      // split = (rng * prob) >> 8
	SUB     R12, R7, R13      // rng - split
	SUB     $1, R13, R13      // rng - split - 1
	TST     $0x800, R10       // bit != 0?
	CSEL    NE, R13, R12, R14 // r
	ADD     $1, R12, R12      // split + 1
	CSEL    NE, R12, ZR, R12  // bit ? split+1 : 0
	ADD     R12, R6, R6       // value += ...
	MOVBU   (R3)(R14), R15    // s = encShift[r]
	MOVBU   (R4)(R14), R7     // rng = encNorm[r]
	ADD     R15, R8, R8       // nbBits += s
	LSL     R15, R6, R6       // value <<= s
	ADD     $1, R9, R9        // consumed++
	CMP     $32, R8
	BLE     loop

done:
	MOVD R6, 0(R5)
	MOVD R7, 8(R5)
	MOVD R8, 16(R5)
	MOVD R9, ret+48(FP)
	RET
