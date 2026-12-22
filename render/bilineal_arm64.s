#include "textflag.h"

// Las instrucciones vectoriales que el ensamblador de Go no conoce van codificadas, con lo que son al lado.

// func bilinealN(o *float32, n int, src *float32, paso int, uv *[6]float64, peso float32)
// Ver bilineal en bilineal.go. n > 0.
TEXT ·bilinealN(SB), NOSPLIT, $0-44
	MOVD  o+0(FP), R0
	MOVD  n+8(FP), R1
	MOVD  src+16(FP), R2
	MOVD  paso+24(FP), R3
	MOVD  uv+32(FP), R4
	FMOVS peso+40(FP), F22
	VLD1  (R4), [V0.D2, V1.D2, V2.D2] // (u0, v0), (du, dv), (x, x)
	WORD  $0x4F03F615 // FMOV V21.4S, #1
	WORD  $0x6F03F603 // FMOV V3.2D, #1

vuelta:
	WORD $0x4EA01C04 // MOV V4, V0
	WORD $0x4E61CC44 // FMLA V4.2D, V2.2D, V1.2D
	WORD $0x4E63D442 // FADD V2.2D, V2.2D, V3.2D
	WORD $0x4EE1B885 // FCVTZS V5.2D, V4.2D
	WORD $0x4E61D8A6 // SCVTF V6.2D, V5.2D
	WORD $0x4EE6D484 // FSUB V4.2D, V4.2D, V6.2D
	WORD $0x0E616884 // FCVTN V4.2S, V4.2D
	WORD $0x0EA4D6A7 // FSUB V7.2S, V21.2S, V4.2S
	WORD $0x4E083CA6 // MOV R6, V5.D[0]
	WORD $0x4E183CA7 // MOV R7, V5.D[1]
	WORD $0x4E8438F4 // ZIP1 V20.4S, V7.4S, V4.4S: 1-fx, fx, 1-fy, fy
	WORD $0x4E080697 // DUP V23.2D, V20.D[0]
	WORD $0x4E947A98 // ZIP2 V24.4S, V20.4S, V20.4S
	WORD $0x6E38DEF7 // FMUL V23.4S, V23.4S, V24.4S
	WORD $0x4F9692F7 // FMUL V23.4S, V23.4S, V22.S[0]: los cuatro pesos
	MADD R3, R2, R7, R8 // R8 = src + v * paso
	ADD  R6<<4, R8, R8
	ADD  R3, R8, R9
	VLD1 (R8), [V16.S4, V17.S4]
	VLD1 (R9), [V18.S4, V19.S4]
	WORD $0x4F979219 // FMUL V25.4S, V16.4S, V23.S[0]
	WORD $0x4FB71239 // FMLA V25.4S, V17.4S, V23.S[1]
	WORD $0x4F971A59 // FMLA V25.4S, V18.4S, V23.S[2]
	WORD $0x4FB71A79 // FMLA V25.4S, V19.4S, V23.S[3]
	VLD1 (R0), [V26.S4]
	WORD $0x4E39D75A // FADD V26.4S, V26.4S, V25.4S
	VST1.P [V26.S4], 16(R0)
	SUBS $1, R1
	BNE  vuelta
	RET
