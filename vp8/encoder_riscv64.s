//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

#include "go_asm.h"
#include "textflag.h"

// func sseRVV(a, b *byte, size int) int
TEXT ·sseRVV(SB), NOSPLIT, $0-32
	MOV a+0(FP), X10
	MOV b+8(FP), X11
	MOV size+16(FP), X12
	MOV X12, X13

	// Keep all 16 lanes even with 128-bit vector registers.
	VSETVLI X12, E32, M4, TA, MA, X0
	VMVVI   $0, V8

row:
	VSETVLI  X12, E8, M1, TA, MA, X0
	VLE8V    (X10), V1
	VLE8V    (X11), V2
	VWSUBUVV V2, V1, V4
	VSETVLI  X12, E16, M2, TA, MA, X0
	VWMACCVV V4, V4, V8

	ADD $32, X10
	ADD $32, X11
	SUB $1, X13
	BNE X13, X0, row

	VSETVLI   X12, E32, M4, TA, MA, X0
	VMVVI     $0, V12
	VREDSUMVS V12, V8, V12
	VMVXS     V12, X14
	MOV       X14, ret+24(FP)
	RET

// Two blocks use lanes 0..3 for the left block and 4..7 for the right.
// Offsets are in bytes, with a source stride of 32.
DATA fdctRows<>+0(SB)/8, $0x6444240460402000
GLOBL fdctRows<>(SB), RODATA|NOPTR, $8

// The transpose interleaves columns of the two blocks. Scatter each
// pair into the same row of the two consecutive output blocks.
DATA fdctOut<>+0(SB)/8, $0x2606240422022000
GLOBL fdctOut<>(SB), RODATA|NOPTR, $8

#define BUTTERFLY \
	VADDVV V4, V1, V16 \
	VADDVV V3, V2, V17 \
	VSUBVV V3, V2, V18 \
	VSUBVV V4, V1, V19 \
	VADDVV V17, V16, V20 \
	VSUBVV V17, V16, V22

// Compute the odd frequencies in 32-bit lanes before rounding.
#define ROTATE(shift) \
	VWMULVX  X14, V18, V24 \
	VWMULVX  X14, V19, V26 \
	VWMACCVX V19, X15, V24 \
	VWMACCVX V18, X9, V26 \
	VSETVLI  X5, E32, M2, TA, MA, X0 \
	VADDVX   X16, V24, V24 \
	VADDVX   X17, V26, V26 \
	VSETVLI  X5, E16, M1, TA, MU, X0 \
	VNSRAWI  shift, V24, V21 \
	VNSRAWI  shift, V26, V23

// func fTransformRVV(src, ref *byte, out *int16, lanes int)
TEXT ·fTransformRVV(SB), NOSPLIT, $64-32
	MOV src+0(FP), X10
	MOV ref+8(FP), X11
	MOV out+16(FP), X12
	MOV lanes+24(FP), X5
	MOV $tmp-64(SP), X13
	MOV $4, X6
	VSETVLI X5, E8, MF2, TA, MA, X0
	BNE X5, X6, two

	MOV $32, X7
	VLSSEG4E8V (X10), X7, V8
	VLSSEG4E8V (X11), X7, V12
	JMP rows

two:
	MOV $fdctRows<>(SB), X7
	VLE8V        (X7), V7
	VLUXSEG4EI8V (X10), V7, V8
	VLUXSEG4EI8V (X11), V7, V12

rows:
	VWSUBUVV V12, V8, V1
	VWSUBUVV V13, V9, V2
	VWSUBUVV V14, V10, V3
	VWSUBUVV V15, V11, V4
	VSETVLI  X5, E16, M1, TA, MA, X0
	BUTTERFLY
	VSLLVI $3, V20, V20
	VSLLVI $3, V22, V22
	MOV $2217, X14
	MOV $5352, X15
	MOV $-5352, X9
	MOV $1812, X16
	MOV $937, X17
	ROTATE($9)

	// Store columns and reload rows for the vertical pass.
	SLLI   $1, X5, X7
	VSE16V V20, (X13)
	ADD    X7, X13, X8
	VSE16V V21, (X8)
	ADD    X7, X8
	VSE16V V22, (X8)
	ADD    X7, X8
	VSE16V V23, (X8)
	VLSEG4E16V (X13), V1

	BUTTERFLY
	VADDVI $7, V20, V20
	VADDVI $7, V22, V22
	VSRAVI $4, V20, V20
	VSRAVI $4, V22, V22
	MOV $12000, X16
	MOV $51000, X17
	ROTATE($16)
	// MU keeps the rounded result where a3 == 0.
	VMSNEVI $0, V19, V0
	VADDVI  $1, V21, V0, V21
	BNE X5, X6, storeTwo

	VSE16V V20, (X12)
	ADD    $8, X12
	VSE16V V21, (X12)
	ADD    $8, X12
	VSE16V V22, (X12)
	ADD    $8, X12
	VSE16V V23, (X12)
	RET

storeTwo:
	MOV $fdctOut<>(SB), X7
	VLE8V    (X7), V7
	VSUXEI8V V20, V7, (X12)
	ADD      $8, X12
	VSUXEI8V V21, V7, (X12)
	ADD      $8, X12
	VSUXEI8V V22, V7, (X12)
	ADD      $8, X12
	VSUXEI8V V23, V7, (X12)
	RET

// Compute 16 signed levels in V8 and dequantized coefficients in V10.
// Widen the products to 32 bits before applying the per-coefficient bias.
#define QUANTIZE \
	VSETIVLI $16, E16, M2, TA, MA, X0 \
	VLE16V   (X10), V2 \
	VSRAVI   $15, V2, V4 \
	VXORVV   V4, V2, V2 \
	VSUBVV   V4, V2, V2 \
	ADD      $qmatrix_sharpen16, X12, X5 \
	VLE16V   (X5), V6 \
	VADDVV   V6, V2, V2 \
	ADD      $qmatrix_iq16, X12, X5 \
	VLE16V   (X5), V6 \
	ADD      $qmatrix_bias, X12, X5 \
	VLE32V   (X5), V16 \
	VWMACCUVV V6, V2, V16 \
	VNSRLWI  $17, V16, V8 \
	MOV      $const_maxLevel, X5 \
	VMINUVX  X5, V8, V8 \
	ADD      $qmatrix_q16, X12, X5 \
	VLE16V   (X5), V6 \
	VXORVV   V4, V8, V8 \
	VSUBVV   V4, V8, V8 \
	VMULVV   V6, V8, V10

// func quantizeRVV(in, out *int16, m *qmatrix)
TEXT ·quantizeRVV(SB), NOSPLIT, $0-24
	MOV in+0(FP), X10
	MOV out+8(FP), X11
	MOV m+16(FP), X12
	QUANTIZE
	VSE16V V8, (X11)
	VSE16V V10, (X10)
	RET

// func quantizeZigzagRVV(in, out *int16, m *qmatrix, first int) int
TEXT ·quantizeZigzagRVV(SB), NOSPLIT, $0-40
	MOV in+0(FP), X10
	MOV out+8(FP), X11
	MOV m+16(FP), X12
	MOV first+24(FP), X13
	MOVH (X10), X14
	QUANTIZE
	VSE16V V10, (X10)
	BEQZ X13, zigzag
	MOVH X14, (X10)

zigzag:
	MOV       $·zigzag(SB), X5
	VLE8V     (X5), V6
	VZEXTVF2  V6, V2
	VRGATHERVV V2, V8, V12
	VSE16V    V12, (X11)

	// The bit length of the 16-bit nonzero mask is the end position.
	VMSNEVI $0, V12, V0
	VMVXS   V0, X5
	MOVHU   X5, X5
	CLZ     X5, X5
	MOV     $64, X6
	SUB     X5, X6
	MAX     X13, X6, X6
	MOV     X6, ret+32(FP)
	RET

// func replayTokensStep(buf *uint16, n int, proba, shift, norm *uint8, state *[3]uint64) int
TEXT ·replayTokensStep(SB), NOSPLIT, $0-56
	MOV buf+0(FP), X10
	MOV n+8(FP), X11
	MOV proba+16(FP), X12
	MOV shift+24(FP), X13
	MOV norm+32(FP), X14
	MOV state+40(FP), X15
	MOV (X15), X16     // value
	MOV 8(X15), X17    // range
	MOV 16(X15), X18   // pending bits
	MOV $0, X19
	MOV $32, X20
	BEQZ X11, done

loop:
	MOVHU (X10), X5
	AND   $2047, X5, X6
	ADD   X12, X6
	MOVBU (X6), X6
	SRLI  $11, X5, X5
	MUL   X17, X6, X6
	SRLI  $8, X6, X6   // split
	ADD   $1, X6, X7
	SUB   X7, X17, X8
	CZEROEQZ X5, X7, X7
	CZEROEQZ X5, X8, X8
	CZERONEZ X5, X6, X6
	OR    X8, X6
	ADD   X7, X16
	ADD   X13, X6, X7
	ADD   X14, X6, X8
	MOVBU (X7), X7
	MOVBU (X8), X17
	ADD   X7, X18
	SLL   X7, X16
	ADD   $2, X10
	ADD   $1, X19
	BLT   X20, X18, done
	BLT   X19, X11, loop

done:
	MOV X16, (X15)
	MOV X17, 8(X15)
	MOV X18, 16(X15)
	MOV X19, ret+48(FP)
	RET
