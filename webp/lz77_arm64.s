//go:build arm64 && !noasm

#include "textflag.h"

// func matchLengthNEON(a, b *uint32, limit int) int
TEXT ·matchLengthNEON(SB), NOSPLIT, $0-32
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	MOVD limit+16(FP), R2

	MOVD $0, R3

loop:
	SUB  R3, R2, R4
	CMP  $4, R4
	BLT  tail

	VLD1  (R0), [V0.S4]
	VLD1  (R1), [V1.S4]
	VCMEQ V1.S4, V0.S4, V2.S4
	VMOV  V2.D[0], R5
	VMOV  V2.D[1], R6
	AND   R6, R5, R7
	CMN   $1, R7
	BNE   tail

	ADD $16, R0
	ADD $16, R1
	ADD $4, R3
	B   loop

tail:
	CMP  R2, R3
	BGE  done

	MOVWU (R0), R5
	MOVWU (R1), R6
	CMP   R6, R5
	BNE   done

	ADD $4, R0
	ADD $4, R1
	ADD $1, R3
	B   tail

done:
	MOVD R3, ret+24(FP)
	RET

// func fillChainMatchesARM64(argb, chain *uint32, size, xsize, window, iterMax, lowEffort int)
TEXT ·fillChainMatchesARM64(SB), NOSPLIT, $0-56
	MOVD argb+0(FP), R0
	MOVD chain+8(FP), R1
	MOVD size+16(FP), R2
	MOVD xsize+24(FP), R3
	MOVD window+32(FP), R4
	MOVD iterMax+40(FP), R5
	MOVD lowEffort+48(FP), R6

	SUB  $2, R2, R7           // base = size - 2
	SUB  $1, R2, R27          // size - 1
	MOVD $4095, R26           // maxLength = 4095

base_loop:
	CMP $0, R7
	BLE finished

	// maxLen = min(size - 1 - base, 4095)
	SUB  R7, R27, R8
	CMP  R26, R8
	CSEL LT, R8, R26, R8      // R8 = maxLen

	// lengthMax = min(maxLen, 256)
	MOVD $256, R9
	CMP  R9, R8
	CSEL LT, R8, R9, R9       // R9 = lengthMax

	// minPos = max(base - window, 0)
	SUBS R4, R7, R10
	CSEL GT, R10, ZR, R10     // R10 = minPos

	ADD  R7<<2, R0, R11       // start = &argb[base]
	MOVD R5, R12              // iter = iterMax
	MOVD $0, R13              // bestLen = 0
	MOVD $0, R14              // bestDist = 0
	MOVW (R1)(R7<<2), R15     // p = int32(chain[base])

	CBNZ R6, start_chain      // if lowEffort != 0, skip xsize & 1 checks

	// Check dist == xsize
	CMP R3, R7
	BLT check_dist1
	SUB R3, R7, R16           // base - xsize
	MOVWU (R0)(R16<<2), R19   // argb[base-xsize] (bestLen == 0)
	MOVWU (R11), R20          // start[0]
	CMP   R20, R19
	BNE   dec_iter_x
	ADD   R16<<2, R0, R21
	MOVD  R11, R22
	MOVD  $0, R23
	SUB   $2, R8, R24
x_cmp2:
	CMP    R24, R23
	BGT    x_cmp1
	MOVD.P 8(R21), R19
	MOVD.P 8(R22), R20
	EOR    R20, R19, R19
	CBNZ   R19, x_diff2
	ADD    $2, R23, R23
	B      x_cmp2
x_diff2:
	CMPW $0, R19
	CINC EQ, R23, R23
	B    x_got
x_cmp1:
	CMP   R8, R23
	BGE   x_got
	MOVWU (R21), R19
	MOVWU (R22), R20
	CMP   R20, R19
	BNE   x_got
	ADD   $1, R23, R23
x_got:
	CMP  R13, R23
	BLE  dec_iter_x
	MOVD R23, R13
	MOVD R3, R14
dec_iter_x:
	SUB  $1, R12, R12

check_dist1:
	// Check dist == 1
	SUB   $1, R7, R16         // base - 1
	ADD   R13, R16, R17       // base - 1 + bestLen
	MOVWU (R0)(R17<<2), R19
	MOVWU (R11)(R13<<2), R20
	CMP   R20, R19
	BNE   dec_iter_1
	ADD   R16<<2, R0, R21
	MOVD  R11, R22
	MOVD  $0, R23
	SUB   $2, R8, R24
d1_cmp2:
	CMP    R24, R23
	BGT    d1_cmp1
	MOVD.P 8(R21), R19
	MOVD.P 8(R22), R20
	EOR    R20, R19, R19
	CBNZ   R19, d1_diff2
	ADD    $2, R23, R23
	B      d1_cmp2
d1_diff2:
	CMPW $0, R19
	CINC EQ, R23, R23
	B    d1_got
d1_cmp1:
	CMP   R8, R23
	BGE   d1_got
	MOVWU (R21), R19
	MOVWU (R22), R20
	CMP   R20, R19
	BNE   d1_got
	ADD   $1, R23, R23
d1_got:
	CMP  R13, R23
	BLE  dec_iter_1
	MOVD R23, R13
	MOVD $1, R14
dec_iter_1:
	SUB  $1, R12, R12
	CMP  R26, R13             // bestLen == maxLength?
	BNE  start_chain
	SUB  $1, R10, R15         // p = minPos - 1

start_chain:
	MOVWU (R11)(R13<<2), R25  // bestArgb = start[bestLen]
	SUB   $2, R8, R24         // maxLen - 2

chain_loop:
	CMP  R10, R15
	BLT  chain_done
	SUBS $1, R12, R12
	BEQ  chain_done

	ADD   R13, R15, R16
	MOVWU (R0)(R16<<2), R19
	CMP   R25, R19
	BNE   chain_next

	ADD  R15<<2, R0, R21
	MOVD R11, R22
	MOVD $0, R23

c_cmp2:
	CMP    R24, R23
	BGT    c_cmp1
	MOVD.P 8(R21), R19
	MOVD.P 8(R22), R20
	EOR    R20, R19, R19
	CBNZ   R19, c_diff2
	ADD    $2, R23, R23
	B      c_cmp2

c_diff2:
	CMPW $0, R19
	CINC EQ, R23, R23
	B    c_got

c_cmp1:
	CMP   R8, R23
	BGE   c_got
	MOVWU (R21), R19
	MOVWU (R22), R20
	CMP   R20, R19
	BNE   c_got
	ADD   $1, R23, R23

c_got:
	CMP  R13, R23
	BLE  chain_next
	MOVD R23, R13
	SUB  R15, R7, R14         // bestDist = base - p
	CMP  R9, R13              // bestLen >= lengthMax?
	BGE  chain_done
	MOVWU (R11)(R13<<2), R25  // bestArgb = start[bestLen]

chain_next:
	MOVW (R1)(R15<<2), R15    // p = int32(chain[p])
	B    chain_loop

chain_done:
	// Propagate backwards while match extends
	MOVD R7, R16              // maxBase = base

prop_loop:
	ORR  R14<<12, R13, R19    // uint32(bestDist)<<12 | uint32(bestLen)
	MOVW R19, (R1)(R7<<2)     // chain[base] = ...
	SUB  $1, R7, R7           // base--

	CBZ R14, base_loop        // bestDist == 0
	CBZ R7, base_loop         // base == 0
	CMP R14, R7               // base < bestDist
	BLT base_loop

	SUB   R14, R7, R17
	MOVWU (R0)(R17<<2), R19
	MOVWU (R0)(R7<<2), R20
	CMP   R20, R19
	BNE   base_loop

	CMP  R26, R13             // bestLen == maxLength?
	BNE  inc_bestlen
	CMP  $1, R14              // bestDist != 1?
	BEQ  prop_loop
	ADD  R26, R7, R17         // base + maxLength
	CMP  R16, R17             // base + maxLength < maxBase?
	BLT  base_loop
	B    prop_loop

inc_bestlen:
	ADD  $1, R13, R13         // bestLen++
	MOVD R7, R16              // maxBase = base
	B    prop_loop

finished:
	RET
