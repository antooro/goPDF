package render

import (
	"strconv"
	"strings"
)

// Más nombres de glifo (lista de Adobe): nombre y código Unicode en hexadecimal. Los frecuentes están en nombresGlifo.
const masNombresGlifo = "" +
	"currency a4 brokenbar a6 dieresis a8 logicalnot ac twosuperior b2 threesuperior b3 acute b4 cedilla b8 " +
	"onesuperior b9 onequarter bc onehalf bd threequarters be Agrave c0 Acircumflex c2 Atilde c3 Egrave c8 " +
	"Ecircumflex ca Edieresis cb Igrave cc Icircumflex ce Idieresis cf Eth d0 Ograve d2 Ocircumflex d4 Otilde d5 " +
	"Ugrave d9 Ucircumflex db Yacute dd Thorn de igrave ec icircumflex ee eth f0 ograve f2 ugrave f9 " +
	"ucircumflex fb yacute fd thorn fe ydieresis ff Amacron 100 amacron 101 Abreve 102 abreve 103 Aogonek 104 " +
	"aogonek 105 Cacute 106 cacute 107 Ccircumflex 108 ccircumflex 109 Cdotaccent 10a cdotaccent 10b Ccaron 10c " +
	"ccaron 10d Dcaron 10e dcaron 10f Dcroat 110 dcroat 111 Emacron 112 emacron 113 Ebreve 114 ebreve 115 " +
	"Edotaccent 116 edotaccent 117 Eogonek 118 eogonek 119 Ecaron 11a ecaron 11b Gcircumflex 11c gcircumflex 11d " +
	"Gbreve 11e gbreve 11f Gdotaccent 120 gdotaccent 121 Gcommaaccent 122 gcommaaccent 123 Hcircumflex 124 " +
	"hcircumflex 125 Hbar 126 hbar 127 Itilde 128 itilde 129 Imacron 12a imacron 12b Ibreve 12c ibreve 12d " +
	"Iogonek 12e iogonek 12f Idotaccent 130 dotlessi 131 IJ 132 ij 133 Jcircumflex 134 jcircumflex 135 " +
	"Kcommaaccent 136 kcommaaccent 137 kgreenlandic 138 Lacute 139 lacute 13a Lcommaaccent 13b lcommaaccent 13c " +
	"Lcaron 13d lcaron 13e Ldot 13f ldot 140 Lslash 141 lslash 142 Nacute 143 nacute 144 Ncommaaccent 145 " +
	"ncommaaccent 146 Ncaron 147 ncaron 148 napostrophe 149 Eng 14a eng 14b Omacron 14c omacron 14d Obreve 14e " +
	"obreve 14f Ohungarumlaut 150 ohungarumlaut 151 OE 152 oe 153 Racute 154 racute 155 Rcommaaccent 156 " +
	"rcommaaccent 157 Rcaron 158 rcaron 159 Sacute 15a sacute 15b Scircumflex 15c scircumflex 15d Scedilla 15e " +
	"scedilla 15f Scaron 160 scaron 161 Tcommaaccent 162 tcommaaccent 163 Tcaron 164 tcaron 165 Tbar 166 " +
	"tbar 167 Utilde 168 utilde 169 Umacron 16a umacron 16b Ubreve 16c ubreve 16d Uring 16e uring 16f " +
	"Uhungarumlaut 170 uhungarumlaut 171 Uogonek 172 uogonek 173 Wcircumflex 174 wcircumflex 175 Ycircumflex 176 " +
	"ycircumflex 177 Ydieresis 178 Zacute 179 zacute 17a Zdotaccent 17b zdotaccent 17c Zcaron 17d zcaron 17e " +
	"longs 17f Ohorn 1a0 ohorn 1a1 Uhorn 1af uhorn 1b0 Aringacute 1fa aringacute 1fb AEacute 1fc aeacute 1fd " +
	"Oslashacute 1fe oslashacute 1ff Scommaaccent 218 scommaaccent 219 circumflex 2c6 caron 2c7 macron 2c9 " +
	"breve 2d8 dotaccent 2d9 ring 2da ogonek 2db tilde 2dc hungarumlaut 2dd gravecomb 300 acutecomb 301 " +
	"tildecomb 303 hookabovecomb 309 dotbelowcomb 323 soliduslongoverlaycmb 338 tonos 384 dieresistonos 385 " +
	"Alphatonos 386 anoteleia 387 Epsilontonos 388 Etatonos 389 Iotatonos 38a Omicrontonos 38c Upsilontonos 38e " +
	"Omegatonos 38f iotadieresistonos 390 Alpha 391 Beta 392 Gamma 393 Delta 394 Epsilon 395 Zeta 396 Eta 397 " +
	"Theta 398 Iota 399 Kappa 39a Lambda 39b Mu 39c Nu 39d Xi 39e Omicron 39f Pi 3a0 Rho 3a1 Sigma 3a3 Tau 3a4 " +
	"Upsilon 3a5 Phi 3a6 Chi 3a7 Psi 3a8 Omega 3a9 Iotadieresis 3aa Upsilondieresis 3ab alphatonos 3ac " +
	"epsilontonos 3ad etatonos 3ae iotatonos 3af upsilondieresistonos 3b0 alpha 3b1 beta 3b2 gamma 3b3 delta 3b4 " +
	"epsilon 3b5 zeta 3b6 eta 3b7 theta 3b8 iota 3b9 kappa 3ba lambda 3bb nu 3bd xi 3be omicron 3bf pi 3c0 " +
	"rho 3c1 sigma1 3c2 sigma 3c3 tau 3c4 upsilon 3c5 phi 3c6 chi 3c7 psi 3c8 omega 3c9 iotadieresis 3ca " +
	"upsilondieresis 3cb omicrontonos 3cc upsilontonos 3cd omegatonos 3ce theta1 3d1 Upsilon1 3d2 phi1 3d5 " +
	"omega1 3d6 Wgrave 1e80 wgrave 1e81 Wacute 1e82 wacute 1e83 Wdieresis 1e84 wdieresis 1e85 Adotbelow 1ea0 " +
	"adotbelow 1ea1 Ahookabove 1ea2 ahookabove 1ea3 Acircumflexacute 1ea4 acircumflexacute 1ea5 " +
	"Acircumflexgrave 1ea6 acircumflexgrave 1ea7 Acircumflexhookabove 1ea8 acircumflexhookabove 1ea9 " +
	"Acircumflextilde 1eaa acircumflextilde 1eab Acircumflexdotbelow 1eac acircumflexdotbelow 1ead " +
	"Abreveacute 1eae abreveacute 1eaf Abrevegrave 1eb0 abrevegrave 1eb1 Abrevehookabove 1eb2 " +
	"abrevehookabove 1eb3 Abrevetilde 1eb4 abrevetilde 1eb5 Abrevedotbelow 1eb6 abrevedotbelow 1eb7 " +
	"Edotbelow 1eb8 edotbelow 1eb9 Ehookabove 1eba ehookabove 1ebb Etilde 1ebc etilde 1ebd Ecircumflexacute 1ebe " +
	"ecircumflexacute 1ebf Ecircumflexgrave 1ec0 ecircumflexgrave 1ec1 Ecircumflexhookabove 1ec2 " +
	"ecircumflexhookabove 1ec3 Ecircumflextilde 1ec4 ecircumflextilde 1ec5 Ecircumflexdotbelow 1ec6 " +
	"ecircumflexdotbelow 1ec7 Ihookabove 1ec8 ihookabove 1ec9 Idotbelow 1eca idotbelow 1ecb Odotbelow 1ecc " +
	"odotbelow 1ecd Ohookabove 1ece ohookabove 1ecf Ocircumflexacute 1ed0 ocircumflexacute 1ed1 " +
	"Ocircumflexgrave 1ed2 ocircumflexgrave 1ed3 Ocircumflexhookabove 1ed4 ocircumflexhookabove 1ed5 " +
	"Ocircumflextilde 1ed6 ocircumflextilde 1ed7 Ocircumflexdotbelow 1ed8 ocircumflexdotbelow 1ed9 " +
	"Ohornacute 1eda ohornacute 1edb Ohorngrave 1edc ohorngrave 1edd Ohornhookabove 1ede ohornhookabove 1edf " +
	"Ohorntilde 1ee0 ohorntilde 1ee1 Ohorndotbelow 1ee2 ohorndotbelow 1ee3 Udotbelow 1ee4 udotbelow 1ee5 " +
	"Uhookabove 1ee6 uhookabove 1ee7 Uhornacute 1ee8 uhornacute 1ee9 Uhorngrave 1eea uhorngrave 1eeb " +
	"Uhornhookabove 1eec uhornhookabove 1eed Uhorntilde 1eee uhorntilde 1eef Uhorndotbelow 1ef0 " +
	"uhorndotbelow 1ef1 Ygrave 1ef2 ygrave 1ef3 Ydotbelow 1ef4 ydotbelow 1ef5 Yhookabove 1ef6 yhookabove 1ef7 " +
	"Ytilde 1ef8 ytilde 1ef9 underscoredbl 2017 quotesinglbase 201a quotereversed 201b quotedblbase 201e " +
	"perthousand 2030 minute 2032 second 2033 guilsinglleft 2039 guilsinglright 203a exclamdbl 203c " +
	"radicalex 203e fraction 2044 nsuperior 207f franc 20a3 lira 20a4 peseta 20a7 dong 20ab Ifraktur 2111 " +
	"weierstrass 2118 Rfraktur 211c trademarksans 2122 Ohm 2126 estimated 212e aleph 2135 per 214c onethird 2153 " +
	"twothirds 2154 oneeighth 215b threeeighths 215c fiveeighths 215d seveneighths 215e arrowleft 2190 " +
	"arrowup 2191 arrowright 2192 arrowdown 2193 arrowboth 2194 arrowupdn 2195 arrowupdnbse 21a8 " +
	"carriagereturn 21b5 arrowdblleft 21d0 arrowdblup 21d1 arrowdblright 21d2 arrowdbldown 21d3 " +
	"arrowdblboth 21d4 partialdiff 2202 existential 2203 emptyset 2205 gradient 2207 element 2208 " +
	"notelement 2209 suchthat 220d product 220f summation 2211 asteriskmath 2217 radical 221a proportional 221d " +
	"infinity 221e orthogonal 221f angle 2220 logicaland 2227 logicalor 2228 intersection 2229 integral 222b " +
	"therefore 2234 similar 223c congruent 2245 approxequal 2248 notequal 2260 equivalence 2261 lessequal 2264 " +
	"greaterequal 2265 propersubset 2282 propersuperset 2283 notsubset 2284 reflexsubset 2286 " +
	"reflexsuperset 2287 circleplus 2295 circlemultiply 2297 perpendicular 22a5 dotmath 22c5 house 2302 " +
	"revlogicalnot 2310 integraltp 2320 integralbt 2321 parenlefttp 239b parenleftex 239c parenleftbt 239d " +
	"parenrighttp 239e parenrightex 239f parenrightbt 23a0 bracketlefttp 23a1 bracketleftex 23a2 " +
	"bracketleftbt 23a3 bracketrighttp 23a4 bracketrightex 23a5 bracketrightbt 23a6 bracelefttp 23a7 " +
	"braceleftmid 23a8 braceleftbt 23a9 braceex 23aa bracerighttp 23ab bracerightmid 23ac bracerightbt 23ad " +
	"integralex 23ae arrowhorizex 23af arrowvertex 23d0 upblock 2580 dnblock 2584 block 2588 lfblock 258c " +
	"rtblock 2590 ltshade 2591 shade 2592 dkshade 2593 filledbox 25a0 filledrect 25ac triagup 25b2 triagrt 25ba " +
	"triagdn 25bc triaglf 25c4 lozenge 25ca circle 25cb invbullet 25d8 invcircle 25d9 openbullet 25e6 " +
	"smileface 263a invsmileface 263b sun 263c female 2640 male 2642 spade 2660 club 2663 heart 2665 " +
	"diamond 2666 musicalnote 266a musicalnotedbl 266b angleleft 3008 angleright 3009 allah fdf2 riyal fdfc "

func init() {
	c := strings.Fields(masNombresGlifo)
	for i := 0; i+1 < len(c); i += 2 {
		v, _ := strconv.ParseUint(c[i+1], 16, 32)
		nombresGlifo[c[i]] = rune(v)
		if _, ya := runaANombre[rune(v)]; !ya {
			runaANombre[rune(v)] = c[i]
		}
	}
}
