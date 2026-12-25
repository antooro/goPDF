#include "textflag.h"

// Las instrucciones vectoriales que el ensamblador de Go no conoce van codificadas, con lo que son al lado.

// func leerMapaNEON(a *argsMapa)
//
// El bucle de leerMapa (ver separadores.go), con las cifras de los dos lados del punto a la vez y sin saltos que dependan
// de cuántas son: una tabla coloca las de la parte entera en los octetos 0 a 7 y las de la decimal en los 8 a 15,
// pegadas a la derecha y con ceros delante, y tres rondas de multiplicar y sumar por parejas dan los dos enteros.
//
//	R0  el contenido            R7  siguiente número       R12 ini del trozo
//	R1  octeto actual           R8  siguiente operador     R13 clases de letra
//	R2  límite                  R9  números del anterior   R14 códigos de operador
//	R3  siguiente grupo         R10 n = R7/8 + R10         R15 tablas de números
//	R4  separadores del grupo   R11 otros del operador     R24, R25 puntos y unos
//	R5  comienzo del grupo      R6  final del mapa         R26 nOtros
//	V27 a V29 pesos, V30 la mayor cifra, V31 ceros en ASCII
TEXT ·leerMapaNEON(SB), NOSPLIT, $0-8
	MOVD a+0(FP), R23
	MOVD 0(R23), R0
	MOVD 8(R23), R1
	MOVD 16(R23), R2
	MOVD 24(R23), R3
	MOVD 32(R23), R4
	MOVD 40(R23), R5
	MOVD 48(R23), R6
	MOVD 56(R23), R7
	MOVD 64(R23), R8
	MOVD 72(R23), R9
	MOVD 80(R23), R10
	MOVD 88(R23), R11
	MOVD 96(R23), R12
	MOVD 104(R23), R13
	MOVD 112(R23), R14
	MOVD 120(R23), R15
	MOVD 128(R23), R26
	MOVD $0x2E2E2E2E2E2E2E2E, R24
	MOVD $0x0101010101010101, R25
	ADD  $5920, R15, R16
	VLD1 (R16), [V27.B16, V28.B16, V29.B16]
	VMOVI $48, V31.B16
	VEOR V30.B16, V30.B16, V30.B16
	MOVD ZR, R22 // la salida: 0, límite

bucle:
	CMP R2, R1
	BGE fin
	CBZ R4, grupo

ficha:
	RBIT  R4, R16
	CLZ   R16, R16
	ADD   R5, R16, R16      // dónde acaba
	MOVBU (R0)(R1), R17     // su primera letra
	MOVBU (R13)(R17), R19
	SUB   R1, R16, R20
	CMP   $1, R19
	BNE   otra

	// Un número. R20: su largo sin el signo; R21: cifras antes del punto; R20-R21: 0, o las de después y el punto.
	CMP  $46, R17
	CSET LT, R21
	SUB  R21, R20, R20
	CMP  $16, R20
	BHI  ajena
	ADD  R1, R21, R21
	ADD  R0, R21, R21
	MOVD (R21), R19
	FMOVQ (R21), F0
	EOR  R24, R19, R19
	SUB  R25, R19, R21
	BIC  R19, R21, R21
	AND  $0x8080808080808080, R21, R21
	RBIT R21, R21
	CLZ  R21, R21
	LSR  $3, R21, R21
	CMP  R20, R21
	CSEL LO, R21, R20, R21
	SUB  R21, R20, R20
	ADD  R21<<5, R20, R21
	ADD  R15, R21, R19
	MOVBU 4608(R19), R19
	CBZ  R19, ajena
	ADD  R21<<4, R15, R21
	FMOVQ (R21), F2
	CMP  $45, R17
	CSET EQ, R17
	ADD  R17<<5, R20, R17
	ADD  R17<<3, R15, R17
	FMOVD 5408(R17), F7
	ADD  R20<<4, R15, R20
	ADD  $4896, R20, R20
	WORD $0x6E3F8401 // SUB V1.16B, V0.16B, V31.16B
	WORD $0x4E020022 // TBL V2.16B, {V1.16B}, V2.16B
	WORD $0x6E2267DE // UMAX V30.16B, V30.16B, V2.16B
	WORD $0x2E3DC043 // UMULL V3.8H, V2.8B, V29.8B
	WORD $0x6E3DC044 // UMULL2 V4.8H, V2.16B, V29.16B
	WORD $0x4E64BC63 // ADDP V3.8H, V3.8H, V4.8H
	WORD $0x2E7CC064 // UMULL V4.4S, V3.4H, V28.4H
	WORD $0x6E7CC065 // UMULL2 V5.4S, V3.8H, V28.8H
	WORD $0x4EA5BC84 // ADDP V4.4S, V4.4S, V5.4S
	WORD $0x2EBBC085 // UMULL V5.2D, V4.2S, V27.2S
	WORD $0x6EBBC086 // UMULL2 V6.2D, V4.4S, V27.4S
	WORD $0x4EE6BCA5 // ADDP V5.2D, V5.2D, V6.2D
	FMOVQ (R20), F6
	WORD $0x6E61D8A5 // UCVTF V5.2D, V5.2D
	WORD $0x6E66DCA5 // FMUL V5.2D, V5.2D, V6.2D
	WORD $0x7E70D8A5 // FADDP D5, V5.2D
	FDIVD F7, F5, F5
	FMOVD.P F5, 8(R7)

avanza:
	// Un separador hasta el espacio es un blanco: ya está leído.
	MOVD  R16, R1
	MOVBU (R0)(R16), R17
	CMP   $32, R17
	BHI   bucle
	ADD   $1, R1, R1
	SUB   $1, R4, R17
	AND   R17, R4, R4
	B     bucle

otra:
	CMP $2, R19
	BEQ avanza // un blanco

	// Un operador de una o dos letras.
	CMP   $3, R19
	BNE   ajena
	CMP   $2, R20
	BHI   ajena
	ADD   R0, R1, R21
	MOVBU 1(R21), R21
	CMP   $2, R20
	CSEL  EQ, R21, ZR, R21
	ADD   R17<<8, R21, R21
	MOVBU (R14)(R21), R21
	CBZ   R21, ajena
	ORR   R11, R21, R21
	SUB   R9, R7, R17
	LSR   $3, R17, R17
	MOVD  $65535, R19
	CMP   R19, R17
	CSEL  LO, R17, R19, R17
	ORR   R17<<16, R21, R21
	SUB   R12, R1, R17
	ORR   R17<<8, R20, R17
	STPW  (R21, R17), (R8)
	ADD   R7>>3, R10, R17
	STPW  (R17, R26), 8(R8)
	ADD   $16, R8, R8
	MOVD  R7, R9
	MOVD  ZR, R11
	B     avanza

grupo:
	ADD  $64, R5, R5
	CMP  R6, R5
	BGE  mapa
	MOVD.P 8(R3), R4
	CBZ  R4, grupo
	B    ficha

mapa:
	MOVD $1, R22 // la ficha acaba en el mapa siguiente
	B    fin

ajena:
	MOVD $2, R22 // no es de las de aquí

fin:
	MOVD R1, 8(R23)
	MOVD R7, 56(R23)
	MOVD R8, 64(R23)
	MOVD R9, 72(R23)
	MOVD R11, 88(R23)
	WORD $0x6E30ABDE // UMAXV B30, V30.16B
	VMOV V30.B[0], R17
	MOVD R17, 136(R23)
	MOVD R22, 144(R23)
	RET
