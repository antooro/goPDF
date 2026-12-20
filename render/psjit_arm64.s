//go:build arm64 && (darwin || linux)

#include "textflag.h"

// llamar(codigo uintptr, arg unsafe.Pointer) uint64: salta al código generado con arg en R0 y
// devuelve lo que deje en R0. El código generado es una hoja: no toca la pila, ni R18, ni R26-R30.
TEXT ·llamar(SB), NOSPLIT, $0-24
	MOVD codigo+0(FP), R1
	MOVD arg+8(FP), R0
	CALL (R1)
	MOVD R0, ret+16(FP)
	RET

// vaciarCache(ini, fin uintptr): limpia la caché de datos y anula la de instrucciones en [ini, fin).
TEXT ·vaciarCache(SB), NOSPLIT, $0-16
	MOVD ini+0(FP), R0
	MOVD fin+8(FP), R1
	AND $~63, R0, R0
	MOVD R0, R2
datos:
	WORD $0xd50b7b22 // dc cvau, x2
	ADD $64, R2, R2
	CMP R1, R2
	BLO datos
	WORD $0xd5033b9f // dsb ish
	MOVD R0, R2
instr:
	WORD $0xd50b7522 // ic ivau, x2
	ADD $64, R2, R2
	CMP R1, R2
	BLO instr
	WORD $0xd5033b9f // dsb ish
	WORD $0xd5033fdf // isb
	RET
