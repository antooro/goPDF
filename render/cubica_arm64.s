#include "textflag.h"

// func cubicaN(px *float32, paso int, cu, cv, s *[4]float32)
// Los 4 x 4 píxeles desde px (paso octetos por fila) por los pesos cu y cv, sin bajar de cero.
TEXT ·cubicaN(SB), NOSPLIT, $0-40
	MOVD px+0(FP), R0
	MOVD paso+8(FP), R1
	MOVD cu+16(FP), R2
	MOVD cv+24(FP), R3
	MOVD s+32(FP), R4
	WORD $0x4C407850 // ld1.4s { v16 }, [x2]
	WORD $0x4C407871 // ld1.4s { v17 }, [x3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909004 // fmul.4s v4, v0, v16[0]
	WORD $0x4FB01024 // fmla.4s v4, v1, v16[1]
	WORD $0x4F901844 // fmla.4s v4, v2, v16[2]
	WORD $0x4FB01864 // fmla.4s v4, v3, v16[3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909005 // fmul.4s v5, v0, v16[0]
	WORD $0x4FB01025 // fmla.4s v5, v1, v16[1]
	WORD $0x4F901845 // fmla.4s v5, v2, v16[2]
	WORD $0x4FB01865 // fmla.4s v5, v3, v16[3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909006 // fmul.4s v6, v0, v16[0]
	WORD $0x4FB01026 // fmla.4s v6, v1, v16[1]
	WORD $0x4F901846 // fmla.4s v6, v2, v16[2]
	WORD $0x4FB01866 // fmla.4s v6, v3, v16[3]
	WORD $0x4CC12800 // ld1.4s { v0, v1, v2, v3 }, [x0], x1
	WORD $0x4F909007 // fmul.4s v7, v0, v16[0]
	WORD $0x4FB01027 // fmla.4s v7, v1, v16[1]
	WORD $0x4F901847 // fmla.4s v7, v2, v16[2]
	WORD $0x4FB01867 // fmla.4s v7, v3, v16[3]
	WORD $0x4F919094 // fmul.4s v20, v4, v17[0]
	WORD $0x4FB110B4 // fmla.4s v20, v5, v17[1]
	WORD $0x4F9118D4 // fmla.4s v20, v6, v17[2]
	WORD $0x4FB118F4 // fmla.4s v20, v7, v17[3]
	WORD $0x4F000415 // movi.4s v21, #0x0
	WORD $0x4E35F694 // fmax.4s v20, v20, v21
	WORD $0x4C007894 // st1.4s { v20 }, [x4]
	RET

// func mezclarFilasN(o, a, b, c, d *float32, cv *[4]float32, n int)
// n píxeles de cuatro filas por los pesos cv.
TEXT ·mezclarFilasN(SB), NOSPLIT, $0-56
	MOVD o+0(FP), R0
	MOVD a+8(FP), R1
	MOVD b+16(FP), R2
	MOVD c+24(FP), R3
	MOVD d+32(FP), R4
	MOVD cv+40(FP), R5
	MOVD n+48(FP), R6
	WORD $0x3DC000B0 // ldr q16, [x5]
	WORD $0x3CC10420 // ldr q0, [x1], #0x10
	WORD $0x3CC10441 // ldr q1, [x2], #0x10
	WORD $0x3CC10462 // ldr q2, [x3], #0x10
	WORD $0x3CC10483 // ldr q3, [x4], #0x10
	WORD $0x4F909004 // fmul.4s v4, v0, v16[0]
	WORD $0x4FB01024 // fmla.4s v4, v1, v16[1]
	WORD $0x4F901844 // fmla.4s v4, v2, v16[2]
	WORD $0x4FB01864 // fmla.4s v4, v3, v16[3]
	WORD $0x3C810404 // str q4, [x0], #0x10
	WORD $0xF10004C6 // subs x6, x6, #0x1
	WORD $0x54FFFEC1 // b.ne 0x4 <ltmp0+0x4>
	RET

// func filaCubicaN(o, fila *float32, desde *int32, pesos *[4]float32, n int, minimo float32)
// Cada píxel de o es la suma de cuatro seguidos de fila, los que empiezan a desde octetos, por sus pesos, sin bajar de
// cero; y el color, dividido por el alfa. Todo a cero si el alfa no pasa de minimo.
TEXT ·filaCubicaN(SB), NOSPLIT, $0-44
	MOVD o+0(FP), R0
	MOVD fila+8(FP), R1
	MOVD desde+16(FP), R2
	MOVD pesos+24(FP), R3
	MOVD n+32(FP), R4
	MOVW minimo+40(FP), R6
	WORD $0x4F000415 // movi.4s v21, #0x0
	WORD $0x4F03F616 // fmov.4s v22, #1.00000000
	WORD $0x4E040CD7 // dup.4s v23, w6
	WORD $0xB8804445 // ldrsw x5, [x2], #0x4
	WORD $0x3CC10470 // ldr q16, [x3], #0x10
	WORD $0x8B050025 // add x5, x1, x5
	WORD $0xAD4004A0 // ldp q0, q1, [x5]
	WORD $0xAD410CA2 // ldp q2, q3, [x5, #0x20]
	WORD $0x4F909004 // fmul.4s v4, v0, v16[0]
	WORD $0x4FB01024 // fmla.4s v4, v1, v16[1]
	WORD $0x4F901844 // fmla.4s v4, v2, v16[2]
	WORD $0x4FB01864 // fmla.4s v4, v3, v16[3]
	WORD $0x4E35F484 // fmax.4s v4, v4, v21
	WORD $0x4E1C0485 // dup.4s v5, v4[3]
	WORD $0x6EB7E4A6 // fcmgt.4s v6, v5, v23
	WORD $0x6E25FC87 // fdiv.4s v7, v4, v5
	WORD $0x4EB6F4A5 // fmin.4s v5, v5, v22
	WORD $0x6E1C04A7 // mov.s v7[3], v5[0]
	WORD $0x4E261CE7 // and.16b v7, v7, v6
	WORD $0x3C810407 // str q7, [x0], #0x10
	WORD $0xF1000484 // subs x4, x4, #0x1
	WORD $0x54FFFDC1 // b.ne 0xc <ltmp0+0xc>
	RET
