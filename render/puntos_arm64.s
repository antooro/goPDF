#include "textflag.h"

// Las cuentas de componerPuntos, un píxel por vector. Van codificadas, con lo que son al lado: son las de la versión en Go
// (ver componerFilaPuntos), con los cuatro canales a la vez.

// func puntosNormalN(f *filaPuntos)
TEXT ·puntosNormalN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0x4F07F600 // fmov.4s v0, #-1.00000000
	WORD $0xBD404801 // ldr s1, [x0, #0x48]
	WORD $0x9360FDB1 // asr x17, x13, #32
	WORD $0x9B107E31 // mul x17, x17, x16
	WORD $0x8B8C8231 // add x17, x17, x12, asr #32
	WORD $0x3CF17922 // ldr q2, [x9, x17, lsl #4]
	WORD $0xBC404543 // ldr s3, [x10], #0x4
	WORD $0x1E210863 // fmul s3, s3, s1
	WORD $0x4F839044 // fmul.4s v4, v2, v3[0]
	WORD $0x3DC00105 // ldr q5, [x8]
	WORD $0x4EA01C06 // mov.16b v6, v0
	WORD $0x4F831046 // fmla.4s v6, v2, v3[0]
	WORD $0x4FA658A4 // fmls.4s v4, v5, v6[3]
	WORD $0x3C810504 // str q4, [x8], #0x10
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFE21 // b.ne -60
	RET

// func puntosMultiplyN(f *filaPuntos)
TEXT ·puntosMultiplyN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0x4F03F600 // fmov.4s v0, #1.00000000
	WORD $0xBD404801 // ldr s1, [x0, #0x48]
	WORD $0x9360FDB1 // asr x17, x13, #32
	WORD $0x9B107E31 // mul x17, x17, x16
	WORD $0x8B8C8231 // add x17, x17, x12, asr #32
	WORD $0x3CF17922 // ldr q2, [x9, x17, lsl #4]
	WORD $0xBC404543 // ldr s3, [x10], #0x4
	WORD $0x1E210863 // fmul s3, s3, s1
	WORD $0x4F839044 // fmul.4s v4, v2, v3[0]
	WORD $0x3DC00105 // ldr q5, [x8]
	WORD $0x4EA01C06 // mov.16b v6, v0
	WORD $0x4F835046 // fmls.4s v6, v2, v3[0]
	WORD $0x4E1C04C6 // dup.4s v6, v6[3]
	WORD $0x4EA5D407 // fsub.4s v7, v0, v5
	WORD $0x4FA79884 // fmul.4s v4, v4, v7[3]
	WORD $0x4F831046 // fmla.4s v6, v2, v3[0]
	WORD $0x4E25CCC4 // fmla.4s v4, v6, v5
	WORD $0x3C810504 // str q4, [x8], #0x10
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFDA1 // b.ne -76
	RET

// func puntosScreenN(f *filaPuntos)
TEXT ·puntosScreenN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0xBD404800 // ldr s0, [x0, #0x48]
	WORD $0x9360FDB1 // asr x17, x13, #32
	WORD $0x9B107E31 // mul x17, x17, x16
	WORD $0x8B8C8231 // add x17, x17, x12, asr #32
	WORD $0x3CF17921 // ldr q1, [x9, x17, lsl #4]
	WORD $0xBC404542 // ldr s2, [x10], #0x4
	WORD $0x1E200842 // fmul s2, s2, s0
	WORD $0x4F829023 // fmul.4s v3, v1, v2[0]
	WORD $0x3DC00104 // ldr q4, [x8]
	WORD $0x4EA41C85 // mov.16b v5, v4
	WORD $0x4F821025 // fmla.4s v5, v1, v2[0]
	WORD $0x4EA4CC65 // fmls.4s v5, v3, v4
	WORD $0x3C810505 // str q5, [x8], #0x10
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFE21 // b.ne -60
	RET

// func puntosDifferenceN(f *filaPuntos)
TEXT ·puntosDifferenceN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0x6F00E400 // movi.2d v0, #0000000000000000
	WORD $0xBD404801 // ldr s1, [x0, #0x48]
	WORD $0x9360FDB1 // asr x17, x13, #32
	WORD $0x9B107E31 // mul x17, x17, x16
	WORD $0x8B8C8231 // add x17, x17, x12, asr #32
	WORD $0x3CF17922 // ldr q2, [x9, x17, lsl #4]
	WORD $0xBC404543 // ldr s3, [x10], #0x4
	WORD $0x1E210863 // fmul s3, s3, s1
	WORD $0x4F839044 // fmul.4s v4, v2, v3[0]
	WORD $0x3DC00105 // ldr q5, [x8]
	WORD $0x4FA498A6 // fmul.4s v6, v5, v4[3]
	WORD $0x4FA59884 // fmul.4s v4, v4, v5[3]
	WORD $0x4EA4F4C4 // fmin.4s v4, v6, v4
	WORD $0x4EA41C86 // mov.16b v6, v4
	WORD $0x6E1C0406 // mov.s v6[3], v0[0]
	WORD $0x4E26D484 // fadd.4s v4, v4, v6
	WORD $0x4EA4D4A4 // fsub.4s v4, v5, v4
	WORD $0x4F831044 // fmla.4s v4, v2, v3[0]
	WORD $0x3C810504 // str q4, [x8], #0x10
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFD81 // b.ne -80
	RET

// func puntosLuminosityN(f *filaPuntos)
TEXT ·puntosLuminosityN(SB), NOSPLIT, $0-8
	MOVD f+0(FP), R0
	WORD $0xA9402408 // ldp x8, x9, [x0]
	WORD $0xA9412C0A // ldp x10, x11, [x0, #0x10]
	WORD $0xA942340C // ldp x12, x13, [x0, #0x20]
	WORD $0xA9433C0E // ldp x14, x15, [x0, #0x30]
	WORD $0xF9402010 // ldr x16, [x0, #0x40]
	WORD $0xBD404800 // ldr s0, [x0, #0x48]
	WORD $0x1E2E1001 // fmov s1, #1.00000000
	WORD $0x3CC4C002 // ldur q2, [x0, #0x4c]
	WORD $0x9360FDB1 // asr x17, x13, #32
	WORD $0x9B107E31 // mul x17, x17, x16
	WORD $0x8B8C8231 // add x17, x17, x12, asr #32
	WORD $0x3CF17923 // ldr q3, [x9, x17, lsl #4]
	WORD $0xBD400144 // ldr s4, [x10]
	WORD $0x1E200884 // fmul s4, s4, s0
	WORD $0x4F849063 // fmul.4s v3, v3, v4[0]
	WORD $0x3DC00104 // ldr q4, [x8]
	WORD $0x6E22DC65 // fmul.4s v5, v3, v2
	WORD $0x6E25D4A5 // faddp.4s v5, v5, v5
	WORD $0x7E30D8A5 // faddp.2s s5, v5
	WORD $0x5FA498A6 // fmul.s s6, s5, v4[3]
	WORD $0x4FA39887 // fmul.4s v7, v4, v3[3]
	WORD $0x6E22DCE7 // fmul.4s v7, v7, v2
	WORD $0x6E27D4E7 // faddp.4s v7, v7, v7
	WORD $0x7E30D8E7 // faddp.2s s7, v7
	WORD $0x1E2140E7 // fneg s7, s7
	WORD $0x5FA418A7 // fmla.s s7, s5, v4[3]
	WORD $0x4E0404E5 // dup.4s v5, v7[0]
	WORD $0x4FA31885 // fmla.4s v5, v4, v3[3]
	WORD $0x4EA51CB0 // mov.16b v16, v5
	WORD $0x6E1C04B0 // mov.s v16[3], v5[0]
	WORD $0x6EB0FA11 // fminv.4s s17, v16
	WORD $0x4E0404C7 // dup.4s v7, v6[0]
	WORD $0x1E202228 // fcmp s17, #0.0
	WORD $0x5400028B // b.lt +80
	WORD $0x6E30FA12 // fmaxv.4s s18, v16
	WORD $0x5E1C0470 // mov s16, v3[3]
	WORD $0x5FA49A11 // fmul.s s17, s16, v4[3]
	WORD $0x1E312240 // fcmp s18, s17
	WORD $0x1E26C644 // fccmp s18, s6, #0x4, gt
	WORD $0x540002CC // b.gt +88
	WORD $0x5E1C0486 // mov s6, v4[3]
	WORD $0x6E1C0625 // mov.s v5[3], v17[0]
	WORD $0x1E303827 // fsub s7, s1, s16
	WORD $0x4F871085 // fmla.4s v5, v4, v7[0]
	WORD $0x1E263824 // fsub s4, s1, s6
	WORD $0x4F841065 // fmla.4s v5, v3, v4[0]
	WORD $0x3C810505 // str q5, [x8], #0x10
	WORD $0x9100114A // add x10, x10, #0x4
	WORD $0x8B0E018C // add x12, x12, x14
	WORD $0x8B0F01AD // add x13, x13, x15
	WORD $0xF100056B // subs x11, x11, #0x1
	WORD $0x54FFFAA1 // b.ne -172
	WORD $0x14000010 // b +64
	WORD $0x1E3138D0 // fsub s16, s6, s17
	WORD $0x1E3018D0 // fdiv s16, s6, s16
	WORD $0x4EA7D4B1 // fsub.4s v17, v5, v7
	WORD $0x4EA71CE5 // mov.16b v5, v7
	WORD $0x4F901225 // fmla.4s v5, v17, v16[0]
	WORD $0x4EA51CB0 // mov.16b v16, v5
	WORD $0x6E1C04B0 // mov.s v16[3], v5[0]
	WORD $0x17FFFFE6 // b -104
	WORD $0x1E263A33 // fsub s19, s17, s6
	WORD $0x1E263A46 // fsub s6, s18, s6
	WORD $0x1E261A66 // fdiv s6, s19, s6
	WORD $0x4EA7D4A5 // fsub.4s v5, v5, v7
	WORD $0x4F8610A7 // fmla.4s v7, v5, v6[0]
	WORD $0x4EA71CE5 // mov.16b v5, v7
	WORD $0x17FFFFE5 // b -108
	RET
