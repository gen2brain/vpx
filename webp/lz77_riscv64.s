//go:build riscv64 && riscv64.rva23u64 && go1.26 && !noasm

#include "textflag.h"

// func matchLengthRVV(a, b *uint32, limit int) int
TEXT ·matchLengthRVV(SB), NOSPLIT, $0-32
	MOV a+0(FP), X10
	MOV b+8(FP), X11
	MOV limit+16(FP), X12

	MOV $0, X13

loop:
	SUB X13, X12, X14
	BEQ X14, X0, done

	VSETVLI X14, E32, M1, TA, MA, X15

	VLE32V  (X10), V1
	VLE32V  (X11), V2
	VMSNEVV V2, V1, V0
	VFIRSTM V0, X16

	BGE X16, X0, found

	SLLI $2, X15, X17
	ADD  X17, X10
	ADD  X17, X11
	ADD  X15, X13
	JMP  loop

found:
	ADD X16, X13

done:
	MOV X13, ret+24(FP)
	RET

// func fillChainMatchesAsm(argb, chain *uint32, size, xsize, window, iterMax, lowEffort int)
TEXT ·fillChainMatchesAsm(SB), NOSPLIT, $0-56
	MOV argb+0(FP), X10
	MOV chain+8(FP), X11
	MOV size+16(FP), X12
	MOV xsize+24(FP), X13
	MOV window+32(FP), X14
	MOV iterMax+40(FP), X15
	MOV lowEffort+48(FP), X16
	SUB $1, X12
	SUB $1, X12, X17 // base
	MOV $4095, X26

baseLoop:
	BGE    X0, X17, finished
	SUB    X17, X12, X18
	MIN    X26, X18, X18     // maxLen
	MOV    $256, X19
	MIN    X18, X19, X19     // lengthMax
	SUB    X14, X17, X20
	MAX    X0, X20, X20      // minPos
	SH2ADD X10, X17, X21     // start
	MOV    X15, X22          // iter
	MOV    $0, X23           // bestLen
	MOV    $0, X24           // bestDist
	SH2ADD X11, X17, X5
	MOVW   (X5), X25         // p, signed to preserve the -1 sentinel
	BNEZ   X16, startChain

	// Probe above and left before walking the hash chain. X30 selects
	// the continuation after the shared prefix comparison.
	BLT  X17, X13, left
	MOV  $2, X30
	SUB  X13, X17, X28
	SUB  $1, X22
	JMP  probe
left:
	MOV  $1, X30
	SUB  $1, X17, X28
	SUB  $1, X22
	JMP  probe
startChain:
	BEQ  X23, X26, propagate
	MOV  $0, X30
chainLoop:
	BLT  X25, X20, propagate
	SUB  $1, X22
	BEQZ X22, propagate
	MOV  X25, X28

probe:
	// Reject candidates that cannot beat bestLen before loading vectors.
	SH2ADD X10, X28, X5
	SH2ADD X5, X23, X6
	SH2ADD X21, X23, X7
	MOVW   (X6), X6
	MOVW   (X7), X7
	BNE    X6, X7, next
	MOV    X21, X6
	MOV    $0, X7
prefix:
	SUB     X7, X18, X8
	VSETVLI X8, E32, M2, TA, MA, X8
	VLE32V  (X5), V2
	VLE32V  (X6), V4
	VMSNEVV V2, V4, V0
	VFIRSTM V0, X9
	BGE     X9, X0, mismatch
	ADD     X8, X7
	SH2ADD  X5, X8, X5
	SH2ADD  X6, X8, X6
	BLT     X7, X18, prefix
	JMP     compare
mismatch:
	ADD X9, X7
compare:
	BGE  X23, X7, next
	MOV  X7, X23
	SUB  X28, X17, X24
	BNEZ X30, next
	BGE  X23, X19, propagate
next:
	BEQZ   X30, follow
	SUB    $1, X30
	BNEZ   X30, left
	JMP    startChain
follow:
	SH2ADD X11, X25, X5
	MOVW   (X5), X25
	JMP    chainLoop

propagate:
	MOV X17, X28 // last base before reaching the length cap
store:
	SLLI   $12, X24, X5
	OR     X23, X5
	SH2ADD X11, X17, X6
	MOVW   X5, (X6)
	SUB    $1, X17
	BEQZ   X24, baseLoop
	BLT    X17, X24, baseLoop
	SUB    X24, X17, X5
	SH2ADD X10, X5, X5
	SH2ADD X10, X17, X6
	MOVW   (X5), X5
	MOVW   (X6), X6
	BNE    X5, X6, baseLoop
	BLT    X23, X26, extend
	MOV    $1, X5
	BEQ    X24, X5, store
	ADD    X26, X17, X5
	BLT    X5, X28, baseLoop
	JMP    store
extend:
	ADD $1, X23
	JMP propagate
finished:
	RET
