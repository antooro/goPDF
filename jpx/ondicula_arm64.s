#include "textflag.h"

// Las instrucciones vectoriales que el ensamblador de Go no conoce van codificadas, con lo que son al lado.

// func bajas53N(d, p, q *int32, n int)
TEXT ·bajas53N(SB), NOSPLIT, $0-32
	MOVD d+0(FP), R0
	MOVD p+8(FP), R1
	MOVD q+16(FP), R2
	MOVD n+24(FP), R3
	VMOVQ $0x0000000200000002, $0x0000000200000002, V30
	SUBS $8, R3
	BLT  resto
ocho:
	VLD1.P 32(R1), [V0.S4, V1.S4]
	VLD1.P 32(R2), [V2.S4, V3.S4]
	VLD1   (R0), [V4.S4, V5.S4]
	VADD V2.S4, V0.S4, V0.S4
	VADD V3.S4, V1.S4, V1.S4
	VADD V30.S4, V0.S4, V0.S4
	VADD V30.S4, V1.S4, V1.S4
	WORD $0x4F3E0400 // SSHR V0.4S, V0.4S, #2
	WORD $0x4F3E0421 // SSHR V1.4S, V1.4S, #2
	VSUB V0.S4, V4.S4, V4.S4
	VSUB V1.S4, V5.S4, V5.S4
	VST1.P [V4.S4, V5.S4], 32(R0)
	SUBS   $8, R3
	BGE    ocho
resto:
	ADDS $8, R3
	BEQ  fin
una:
	MOVW.P 4(R1), R4
	MOVW.P 4(R2), R5
	MOVW   (R0), R6
	ADDW R5, R4, R4
	ADDW $2, R4, R4
	ASRW $2, R4, R4
	SUBW R4, R6, R6
	MOVW.P R6, 4(R0)
	SUBS $1, R3
	BNE  una
fin:
	RET

// func altas53N(d, p, q *int32, n int)
TEXT ·altas53N(SB), NOSPLIT, $0-32
	MOVD d+0(FP), R0
	MOVD p+8(FP), R1
	MOVD q+16(FP), R2
	MOVD n+24(FP), R3
	SUBS $8, R3
	BLT  resto
ocho:
	VLD1.P 32(R1), [V0.S4, V1.S4]
	VLD1.P 32(R2), [V2.S4, V3.S4]
	VLD1   (R0), [V4.S4, V5.S4]
	VADD V2.S4, V0.S4, V0.S4
	VADD V3.S4, V1.S4, V1.S4
	WORD $0x4F3F0400 // SSHR V0.4S, V0.4S, #1
	WORD $0x4F3F0421 // SSHR V1.4S, V1.4S, #1
	VADD V0.S4, V4.S4, V4.S4
	VADD V1.S4, V5.S4, V5.S4
	VST1.P [V4.S4, V5.S4], 32(R0)
	SUBS   $8, R3
	BGE    ocho
resto:
	ADDS $8, R3
	BEQ  fin
una:
	MOVW.P 4(R1), R4
	MOVW.P 4(R2), R5
	MOVW   (R0), R6
	ADDW R5, R4, R4
	ASRW $1, R4, R4
	ADDW R4, R6, R6
	MOVW.P R6, 4(R0)
	SUBS $1, R3
	BNE  una
fin:
	RET

// func elevar97N(d, p, q *float32, n int, c float32)
TEXT ·elevar97N(SB), NOSPLIT, $0-36
	MOVD d+0(FP), R0
	MOVD p+8(FP), R1
	MOVD q+16(FP), R2
	MOVD n+24(FP), R3
	FMOVS c+32(FP), F31
	VDUP V31.S[0], V31.S4
	SUBS $8, R3
	BLT  resto
ocho:
	VLD1.P 32(R1), [V0.S4, V1.S4]
	VLD1.P 32(R2), [V2.S4, V3.S4]
	VLD1   (R0), [V4.S4, V5.S4]
	WORD $0x4E22D400 // FADD V0.4S, V0.4S, V2.4S
	WORD $0x4E23D421 // FADD V1.4S, V1.4S, V3.4S
	WORD $0x6E3FDC00 // FMUL V0.4S, V0.4S, V31.4S
	WORD $0x6E3FDC21 // FMUL V1.4S, V1.4S, V31.4S
	WORD $0x4EA0D484 // FSUB V4.4S, V4.4S, V0.4S
	WORD $0x4EA1D4A5 // FSUB V5.4S, V5.4S, V1.4S
	VST1.P [V4.S4, V5.S4], 32(R0)
	SUBS   $8, R3
	BGE    ocho
resto:
	ADDS $8, R3
	BEQ  fin
una:
	FMOVS.P 4(R1), F0
	FMOVS.P 4(R2), F1
	FMOVS   (R0), F2
	FADDS F1, F0, F0
	FMULS F31, F0, F0
	FSUBS F0, F2, F2
	FMOVS.P F2, 4(R0)
	SUBS $1, R3
	BNE  una
fin:
	RET

// func escalar97N(d *float32, n int, c float32)
TEXT ·escalar97N(SB), NOSPLIT, $0-20
	MOVD  d+0(FP), R0
	MOVD  n+8(FP), R3
	FMOVS c+16(FP), F31
	VDUP  V31.S[0], V31.S4
	SUBS  $8, R3
	BLT   resto
ocho:
	VLD1   (R0), [V0.S4, V1.S4]
	WORD   $0x6E3FDC00 // FMUL V0.4S, V0.4S, V31.4S
	WORD   $0x6E3FDC21 // FMUL V1.4S, V1.4S, V31.4S
	VST1.P [V0.S4, V1.S4], 32(R0)
	SUBS   $8, R3
	BGE    ocho
resto:
	ADDS $8, R3
	BEQ  fin
una:
	FMOVS   (R0), F0
	FMULS   F31, F0, F0
	FMOVS.P F0, 4(R0)
	SUBS    $1, R3
	BNE     una
fin:
	RET
