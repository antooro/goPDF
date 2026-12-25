#include "textflag.h"

// Un tramo de un flujo: lo mismo que una vuelta del bucle rápido de porTramos con marcas (uint16). Si algo no encaja,
// salta a FUERA sin haber gastado nada; las copias de más de 16 siguen en COPIA y vuelven a SIGUE.
//
//	B bits pendientes  N cuántos  I entrada  O salida  T tabla de tramos  D tabla de distancias  E tramo ya buscado
//	BASE comienzo de la salida  R26 sinCopia  R20 a R25 de paso
#define TRAMO(B, N, I, O, T, D, E, BASE, FUERA, COPIA, SIGUE) \
	MOVD  (I), R20              \
	LSL   N, R20, R20           \
	ORR   R20, B, B             \
	EOR   $63, N, R21           \
	ADD   R21>>3, I, I          \
	ORR   $56, N, N             \
	TBNZ  $63, E, FUERA         \
	UBFX  $48, E, $4, R21       \
	LSR   R21, B, R20           \
	AND   $511, R20, R22        \
	MOVWU (D)(R22<<2), R23      \
	LSR   $54, E, R24           \
	CMP   $0, R24               \
	CSEL  EQ, R26, R23, R23     \
	AND   $31, R23, R22         \
	ADD   R22, R21, R21         \
	LSR   R22, R20, R20         \
	UBFX  $8, R23, $4, R22      \
	ADD   R22, R21, R21         \
	MOVD  $1, R25               \
	LSL   R22, R25, R25         \
	SUB   $1, R25, R25          \
	AND   R20, R25, R25         \
	LSR   R22, R20, R20         \
	ADD   R23>>12, R25, R25     \
	UBFX  $52, E, $2, R22       \
	ADD   R22<<1, O, R22        \
	SUB   R25<<1, R22, R25      \
	TST   $0xFF, R23            \
	BEQ   FUERA                 \
	CMP   BASE, R25             \
	BLO   FUERA                 \
	LSR   $16, R23, R23         \
	CBZ   R23, FUERA            \
	MOVD  E, (O)                \
	MOVD  R20, B                \
	SUB   R21, N, N             \
	AND   $2047, R20, R20       \
	MOVD  (T)(R20<<3), E        \
	FLDPQ (R25), (F0, F1)       \
	FSTPQ (F0, F1), (R22)       \
	ADD   R24<<1, R22, O        \
	CMP   $16, R24              \
	BHI   COPIA                 \
SIGUE:

#define RESTO(COPIA, SIGUE) \
COPIA: \
	SUB   $16, R24, R24         \
	ADD   $32, R25, R25         \
	ADD   $32, R22, R22         \
	FLDPQ (R25), (F0, F1)       \
	FSTPQ (F0, F1), (R22)       \
	CMP   $16, R24              \
	BHI   COPIA                 \
	B     SIGUE

// func dosTramosNEON(a, b *flujoTramos, n int) int
TEXT ·dosTramosNEON(SB), NOSPLIT, $0-32
	MOVD a+0(FP), R0
	MOVD b+8(FP), R1
	MOVD n+16(FP), R2
	LDP  0(R0), (R3, R4)
	LDP  16(R0), (R5, R6)
	LDP  32(R0), (R10, R7)
	MOVD 48(R0), R8
	LDP  0(R1), (R11, R12)
	LDP  16(R1), (R13, R14)
	LDP  32(R1), (R19, R15)
	MOVD 48(R1), R16
	MOVD $0x10080, R26
	// El primer tramo de cada uno, con los bits recargados.
	MOVD (R5), R20
	LSL  R4, R20, R20
	ORR  R20, R3, R3
	EOR  $63, R4, R21
	ADD  R21>>3, R5, R5
	ORR  $56, R4, R4
	AND  $2047, R3, R20
	MOVD (R7)(R20<<3), R9
	MOVD (R13), R20
	LSL  R12, R20, R20
	ORR  R20, R11, R11
	EOR  $63, R12, R21
	ADD  R21>>3, R13, R13
	ORR  $56, R12, R12
	AND  $2047, R11, R20
	MOVD (R15)(R20<<3), R17

vuelta:
	CBZ R2, acaba
	SUB $1, R2, R2
	TRAMO(R3, R4, R5, R6, R7, R8, R9, R10, fueraA, copiaA, sigueA)
	TRAMO(R11, R12, R13, R14, R15, R16, R17, R19, fueraB, copiaB, sigueB)
	B vuelta

	RESTO(copiaA, sigueA)
	RESTO(copiaB, sigueB)

fueraA:
	MOVD $1, R20
	B    guardar

fueraB:
	MOVD $2, R20
	B    guardar

acaba:
	MOVD $0, R20

guardar:
	STP  (R3, R4), 0(R0)
	STP  (R5, R6), 16(R0)
	STP  (R11, R12), 0(R1)
	STP  (R13, R14), 16(R1)
	MOVD R20, ret+24(FP)
	RET
