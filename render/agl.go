package render

import (
	"sort"
	"strconv"
	"strings"
)

// El resto de los nombres de la Adobe Glyph List (los que son un solo carácter), que no están en nombresGlifo: "nombre
// hexadecimal\n", ordenados por nombre. Salen de su glyphlist.txt, que lleva esta licencia:
//
// Copyright 2002-2019 Adobe (http://www.adobe.com/).
//
// Redistribution and use in source and binary forms, with or
// without modification, are permitted provided that the
// following conditions are met:
//
// Redistributions of source code must retain the above
// copyright notice, this list of conditions and the following
// disclaimer.
//
// Redistributions in binary form must reproduce the above
// copyright notice, this list of conditions and the following
// disclaimer in the documentation and/or other materials
// provided with the distribution.
//
// Neither the name of Adobe nor the names of its contributors
// may be used to endorse or promote products derived from this
// software without specific prior written permission.
//
// THIS SOFTWARE IS PROVIDED BY THE COPYRIGHT HOLDERS AND
// CONTRIBUTORS "AS IS" AND ANY EXPRESS OR IMPLIED WARRANTIES,
// INCLUDING, BUT NOT LIMITED TO, THE IMPLIED WARRANTIES OF
// MERCHANTABILITY AND FITNESS FOR A PARTICULAR PURPOSE ARE
// DISCLAIMED. IN NO EVENT SHALL THE COPYRIGHT HOLDER OR
// CONTRIBUTORS BE LIABLE FOR ANY DIRECT, INDIRECT, INCIDENTAL,
// SPECIAL, EXEMPLARY, OR CONSEQUENTIAL DAMAGES (INCLUDING, BUT
// NOT LIMITED TO, PROCUREMENT OF SUBSTITUTE GOODS OR SERVICES;
// LOSS OF USE, DATA, OR PROFITS; OR BUSINESS INTERRUPTION)
// HOWEVER CAUSED AND ON ANY THEORY OF LIABILITY, WHETHER IN
// CONTRACT, STRICT LIABILITY, OR TORT (INCLUDING NEGLIGENCE OR
// OTHERWISE) ARISING IN ANY WAY OUT OF THE USE OF THIS
// SOFTWARE, EVEN IF ADVISED OF THE POSSIBILITY OF SUCH DAMAGE.
const nombresAGL = "" +
	"AEmacron 1e2\nAbrevecyrillic 4d0\nAcaron 1cd\nAcircle 24b6\nAcyrillic 410\nAdblgrave 200\n" +
	"Adieresiscyrillic 4d2\nAdieresismacron 1de\nAdotmacron 1e0\nAiecyrillic 4d4\nAinvertedbreve 202\n" +
	"Amonospace ff21\nAringbelow 1e00\nAybarmenian 531\nBcircle 24b7\nBdotaccent 1e02\nBdotbelow 1e04\n" +
	"Becyrillic 411\nBenarmenian 532\nBhook 181\nBlinebelow 1e06\nBmonospace ff22\nBtopbar 182\nCaarmenian 53e\n" +
	"Ccedillaacute 1e08\nCcircle 24b8\nCdot 10a\nChaarmenian 549\nCheabkhasiancyrillic 4bc\nChecyrillic 427\n" +
	"Chedescenderabkhasiancyrillic 4be\nChedescendercyrillic 4b6\nChedieresiscyrillic 4f4\nCheharmenian 543\n" +
	"Chekhakassiancyrillic 4cb\nCheverticalstrokecyrillic 4b8\nChook 187\nCmonospace ff23\nCoarmenian 551\nDZ 1f1\n" +
	"DZcaron 1c4\nDaarmenian 534\nDafrican 189\nDcedilla 1e10\nDcircle 24b9\nDcircumflexbelow 1e12\nDdotaccent 1e0a\n" +
	"Ddotbelow 1e0c\nDecyrillic 414\nDeicoptic 3ee\nDeltagreek 394\nDhook 18a\nDigammagreek 3dc\nDjecyrillic 402\n" +
	"Dlinebelow 1e0e\nDmonospace ff24\nDslash 110\nDtopbar 18b\nDz 1f2\nDzcaron 1c5\nDzeabkhasiancyrillic 4e0\n" +
	"Dzecyrillic 405\nDzhecyrillic 40f\nEcedillabreve 1e1c\nEcharmenian 535\nEcircle 24ba\nEcircumflexbelow 1e18\n" +
	"Ecyrillic 404\nEdblgrave 204\nEdot 116\nEfcyrillic 424\nEharmenian 537\nEightroman 2167\nEinvertedbreve 206\n" +
	"Eiotifiedcyrillic 464\nElcyrillic 41b\nElevenroman 216a\nEmacronacute 1e16\nEmacrongrave 1e14\nEmcyrillic 41c\n" +
	"Emonospace ff25\nEncyrillic 41d\nEndescendercyrillic 4a2\nEnghecyrillic 4a4\nEnhookcyrillic 4c7\nEopen 190\n" +
	"Ercyrillic 420\nEreversed 18e\nEreversedcyrillic 42d\nEscyrillic 421\nEsdescendercyrillic 4aa\nEsh 1a9\n" +
	"Etarmenian 538\nEtildebelow 1e1a\nEzh 1b7\nEzhcaron 1ee\nEzhreversed 1b8\nFcircle 24bb\nFdotaccent 1e1e\n" +
	"Feharmenian 556\nFeicoptic 3e4\nFhook 191\nFitacyrillic 472\nFiveroman 2164\nFmonospace ff26\nFourroman 2163\n" +
	"GBsquare 3387\nGacute 1f4\nGammaafrican 194\nGangiacoptic 3ea\nGcaron 1e6\nGcedilla 122\nGcircle 24bc\n" +
	"Gdot 120\nGecyrillic 413\nGhadarmenian 542\nGhemiddlehookcyrillic 494\nGhestrokecyrillic 492\n" +
	"Gheupturncyrillic 490\nGhook 193\nGimarmenian 533\nGjecyrillic 403\nGmacron 1e20\nGmonospace ff27\n" +
	"Gsmallhook 29b\nGstroke 1e4\nH18533 25cf\nH18543 25aa\nH18551 25ab\nH22073 25a1\nHPsquare 33cb\n" +
	"Haabkhasiancyrillic 4a8\nHadescendercyrillic 4b2\nHardsigncyrillic 42a\nHbrevebelow 1e2a\nHcedilla 1e28\n" +
	"Hcircle 24bd\nHdieresis 1e26\nHdotaccent 1e22\nHdotbelow 1e24\nHmonospace ff28\nHoarmenian 540\nHoricoptic 3e8\n" +
	"Hzsquare 3390\nIAcyrillic 42f\nIUcyrillic 42e\nIcaron 1cf\nIcircle 24be\nIcyrillic 406\nIdblgrave 208\n" +
	"Idieresisacute 1e2e\nIdieresiscyrillic 4e4\nIdot 130\nIebrevecyrillic 4d6\nIecyrillic 415\nIicyrillic 418\n" +
	"Iinvertedbreve 20a\nIishortcyrillic 419\nImacroncyrillic 4e2\nImonospace ff29\nIniarmenian 53b\nIocyrillic 401\n" +
	"Iotaafrican 196\nIstroke 197\nItildebelow 1e2c\nIzhitsacyrillic 474\nIzhitsadblgravecyrillic 476\n" +
	"Jaarmenian 541\nJcircle 24bf\nJecyrillic 408\nJheharmenian 54b\nJmonospace ff2a\nKBsquare 3385\nKKsquare 33cd\n" +
	"Kabashkircyrillic 4a0\nKacute 1e30\nKacyrillic 41a\nKadescendercyrillic 49a\nKahookcyrillic 4c3\n" +
	"Kastrokecyrillic 49e\nKaverticalstrokecyrillic 49c\nKcaron 1e8\nKcedilla 136\nKcircle 24c0\nKdotbelow 1e32\n" +
	"Keharmenian 554\nKenarmenian 53f\nKhacyrillic 425\nKheicoptic 3e6\nKhook 198\nKjecyrillic 40c\nKlinebelow 1e34\n" +
	"Kmonospace ff2b\nKoppacyrillic 480\nKoppagreek 3de\nKsicyrillic 46e\nLJ 1c7\nLcedilla 13b\nLcircle 24c1\n" +
	"Lcircumflexbelow 1e3c\nLdotaccent 13f\nLdotbelow 1e36\nLdotbelowmacron 1e38\nLiwnarmenian 53c\nLj 1c8\n" +
	"Ljecyrillic 409\nLlinebelow 1e3a\nLmonospace ff2c\nMBsquare 3386\nMacute 1e3e\nMcircle 24c2\nMdotaccent 1e40\n" +
	"Mdotbelow 1e42\nMenarmenian 544\nMmonospace ff2d\nMturned 19c\nNJ 1ca\nNcedilla 145\nNcircle 24c3\n" +
	"Ncircumflexbelow 1e4a\nNdotaccent 1e44\nNdotbelow 1e46\nNhookleft 19d\nNineroman 2168\nNj 1cb\nNjecyrillic 40a\n" +
	"Nlinebelow 1e48\nNmonospace ff2e\nNowarmenian 546\nObarredcyrillic 4e8\nObarreddieresiscyrillic 4ea\n" +
	"Ocaron 1d1\nOcenteredtilde 19f\nOcircle 24c4\nOcyrillic 41e\nOdblacute 150\nOdblgrave 20c\n" +
	"Odieresiscyrillic 4e6\nOharmenian 555\nOi 1a2\nOinvertedbreve 20e\nOmacronacute 1e52\nOmacrongrave 1e50\n" +
	"Omegacyrillic 460\nOmegagreek 3a9\nOmegaroundcyrillic 47a\nOmegatitlocyrillic 47c\nOmonospace ff2f\n" +
	"Oneroman 2160\nOogonek 1ea\nOogonekmacron 1ec\nOopen 186\nOstrokeacute 1fe\nOtcyrillic 47e\nOtildeacute 1e4c\n" +
	"Otildedieresis 1e4e\nPacute 1e54\nPcircle 24c5\nPdotaccent 1e56\nPecyrillic 41f\nPeharmenian 54a\n" +
	"Pemiddlehookcyrillic 4a6\nPhook 1a4\nPiwrarmenian 553\nPmonospace ff30\nPsicyrillic 470\nQcircle 24c6\n" +
	"Qmonospace ff31\nRaarmenian 54c\nRcedilla 156\nRcircle 24c7\nRdblgrave 210\nRdotaccent 1e58\nRdotbelow 1e5a\n" +
	"Rdotbelowmacron 1e5c\nReharmenian 550\nRinvertedbreve 212\nRlinebelow 1e5e\nRmonospace ff32\n" +
	"Rsmallinverted 281\nRsmallinvertedsuperior 2b6\nSF010000 250c\nSF020000 2514\nSF030000 2510\nSF040000 2518\n" +
	"SF050000 253c\nSF060000 252c\nSF070000 2534\nSF080000 251c\nSF090000 2524\nSF100000 2500\nSF110000 2502\n" +
	"SF190000 2561\nSF200000 2562\nSF210000 2556\nSF220000 2555\nSF230000 2563\nSF240000 2551\nSF250000 2557\n" +
	"SF260000 255d\nSF270000 255c\nSF280000 255b\nSF360000 255e\nSF370000 255f\nSF380000 255a\nSF390000 2554\n" +
	"SF400000 2569\nSF410000 2566\nSF420000 2560\nSF430000 2550\nSF440000 256c\nSF450000 2567\nSF460000 2568\n" +
	"SF470000 2564\nSF480000 2565\nSF490000 2559\nSF500000 2558\nSF510000 2552\nSF520000 2553\nSF530000 256b\n" +
	"SF540000 256a\nSacutedotaccent 1e64\nSampigreek 3e0\nScarondotaccent 1e66\nSchwa 18f\nSchwacyrillic 4d8\n" +
	"Schwadieresiscyrillic 4da\nScircle 24c8\nSdotaccent 1e60\nSdotbelow 1e62\nSdotbelowdotaccent 1e68\n" +
	"Seharmenian 54d\nSevenroman 2166\nShaarmenian 547\nShacyrillic 428\nShchacyrillic 429\nSheicoptic 3e2\n" +
	"Shhacyrillic 4ba\nShimacoptic 3ec\nSixroman 2165\nSmonospace ff33\nSoftsigncyrillic 42c\nStigmagreek 3da\n" +
	"Tcedilla 162\nTcircle 24c9\nTcircumflexbelow 1e70\nTdotaccent 1e6a\nTdotbelow 1e6c\nTecyrillic 422\n" +
	"Tedescendercyrillic 4ac\nTenroman 2169\nTetsecyrillic 4b4\nThook 1ac\nThreeroman 2162\nTiwnarmenian 54f\n" +
	"Tlinebelow 1e6e\nTmonospace ff34\nToarmenian 539\nTonefive 1bc\nTonesix 184\nTonetwo 1a7\nTretroflexhook 1ae\n" +
	"Tsecyrillic 426\nTshecyrillic 40b\nTwelveroman 216b\nTworoman 2161\nUcaron 1d3\nUcircle 24ca\n" +
	"Ucircumflexbelow 1e76\nUcyrillic 423\nUdblacute 170\nUdblgrave 214\nUdieresisacute 1d7\nUdieresisbelow 1e72\n" +
	"Udieresiscaron 1d9\nUdieresiscyrillic 4f0\nUdieresisgrave 1db\nUdieresismacron 1d5\nUhungarumlautcyrillic 4f2\n" +
	"Uinvertedbreve 216\nUkcyrillic 478\nUmacroncyrillic 4ee\nUmacrondieresis 1e7a\nUmonospace ff35\n" +
	"Upsilonacutehooksymbolgreek 3d3\nUpsilonafrican 1b1\nUpsilondieresishooksymbolgreek 3d4\nUpsilonhooksymbol 3d2\n" +
	"Ushortcyrillic 40e\nUstraightcyrillic 4ae\nUstraightstrokecyrillic 4b0\nUtildeacute 1e78\nUtildebelow 1e74\n" +
	"Vcircle 24cb\nVdotbelow 1e7e\nVecyrillic 412\nVewarmenian 54e\nVhook 1b2\nVmonospace ff36\nVoarmenian 548\n" +
	"Vtilde 1e7c\nWcircle 24cc\nWdotaccent 1e86\nWdotbelow 1e88\nWmonospace ff37\nXcircle 24cd\nXdieresis 1e8c\n" +
	"Xdotaccent 1e8a\nXeharmenian 53d\nXmonospace ff38\nYatcyrillic 462\nYcircle 24ce\nYdotaccent 1e8e\n" +
	"Yericyrillic 42b\nYerudieresiscyrillic 4f8\nYhook 1b3\nYiarmenian 545\nYicyrillic 407\nYiwnarmenian 552\n" +
	"Ymonospace ff39\nYusbigcyrillic 46a\nYusbigiotifiedcyrillic 46c\nYuslittlecyrillic 466\n" +
	"Yuslittleiotifiedcyrillic 468\nZaarmenian 536\nZcircle 24cf\nZcircumflex 1e90\nZdot 17b\nZdotbelow 1e92\n" +
	"Zecyrillic 417\nZedescendercyrillic 498\nZedieresiscyrillic 4de\nZhearmenian 53a\nZhebrevecyrillic 4c1\n" +
	"Zhecyrillic 416\nZhedescendercyrillic 496\nZhedieresiscyrillic 4dc\nZlinebelow 1e94\nZmonospace ff3a\n" +
	"Zstroke 1b5\naabengali 986\naadeva 906\naagujarati a86\naagurmukhi a06\naamatragurmukhi a3e\naarusquare 3303\n" +
	"aavowelsignbengali 9be\naavowelsigndeva 93e\naavowelsigngujarati abe\nabbreviationmarkarmenian 55f\n" +
	"abbreviationsigndeva 970\nabengali 985\nabopomofo 311a\nabrevecyrillic 4d1\nacaron 1ce\nacircle 24d0\n" +
	"acutebelowcmb 317\nacutecmb 301\nacutedeva 954\nacutelowmod 2cf\nacutetonecmb 341\nacyrillic 430\n" +
	"adblgrave 201\naddakgurmukhi a71\nadeva 905\nadieresiscyrillic 4d3\nadieresismacron 1df\nadotmacron 1e1\n" +
	"aekorean 3150\naemacron 1e3\nafii00208 2015\nafii08941 20a4\nafii10017 410\nafii10018 411\nafii10019 412\n" +
	"afii10020 413\nafii10021 414\nafii10022 415\nafii10023 401\nafii10024 416\nafii10025 417\nafii10026 418\n" +
	"afii10027 419\nafii10028 41a\nafii10029 41b\nafii10030 41c\nafii10031 41d\nafii10032 41e\nafii10033 41f\n" +
	"afii10034 420\nafii10035 421\nafii10036 422\nafii10037 423\nafii10038 424\nafii10039 425\nafii10040 426\n" +
	"afii10041 427\nafii10042 428\nafii10043 429\nafii10044 42a\nafii10045 42b\nafii10046 42c\nafii10047 42d\n" +
	"afii10048 42e\nafii10049 42f\nafii10050 490\nafii10051 402\nafii10052 403\nafii10053 404\nafii10054 405\n" +
	"afii10055 406\nafii10056 407\nafii10057 408\nafii10058 409\nafii10059 40a\nafii10060 40b\nafii10061 40c\n" +
	"afii10062 40e\nafii10065 430\nafii10066 431\nafii10067 432\nafii10068 433\nafii10069 434\nafii10070 435\n" +
	"afii10071 451\nafii10072 436\nafii10073 437\nafii10074 438\nafii10075 439\nafii10076 43a\nafii10077 43b\n" +
	"afii10078 43c\nafii10079 43d\nafii10080 43e\nafii10081 43f\nafii10082 440\nafii10083 441\nafii10084 442\n" +
	"afii10085 443\nafii10086 444\nafii10087 445\nafii10088 446\nafii10089 447\nafii10090 448\nafii10091 449\n" +
	"afii10092 44a\nafii10093 44b\nafii10094 44c\nafii10095 44d\nafii10096 44e\nafii10097 44f\nafii10098 491\n" +
	"afii10099 452\nafii10100 453\nafii10101 454\nafii10102 455\nafii10103 456\nafii10104 457\nafii10105 458\n" +
	"afii10106 459\nafii10107 45a\nafii10108 45b\nafii10109 45c\nafii10110 45e\nafii10145 40f\nafii10146 462\n" +
	"afii10147 472\nafii10148 474\nafii10193 45f\nafii10194 463\nafii10195 473\nafii10196 475\nafii10846 4d9\n" +
	"afii299 200e\nafii300 200f\nafii301 200d\nafii57381 66a\nafii57388 60c\nafii57392 660\nafii57393 661\n" +
	"afii57394 662\nafii57395 663\nafii57396 664\nafii57397 665\nafii57398 666\nafii57399 667\nafii57400 668\n" +
	"afii57401 669\nafii57403 61b\nafii57407 61f\nafii57409 621\nafii57410 622\nafii57411 623\nafii57412 624\n" +
	"afii57413 625\nafii57414 626\nafii57415 627\nafii57416 628\nafii57417 629\nafii57418 62a\nafii57419 62b\n" +
	"afii57420 62c\nafii57421 62d\nafii57422 62e\nafii57423 62f\nafii57424 630\nafii57425 631\nafii57426 632\n" +
	"afii57427 633\nafii57428 634\nafii57429 635\nafii57430 636\nafii57431 637\nafii57432 638\nafii57433 639\n" +
	"afii57434 63a\nafii57440 640\nafii57441 641\nafii57442 642\nafii57443 643\nafii57444 644\nafii57445 645\n" +
	"afii57446 646\nafii57448 648\nafii57449 649\nafii57450 64a\nafii57451 64b\nafii57452 64c\nafii57453 64d\n" +
	"afii57454 64e\nafii57455 64f\nafii57456 650\nafii57457 651\nafii57458 652\nafii57470 647\nafii57505 6a4\n" +
	"afii57506 67e\nafii57507 686\nafii57508 698\nafii57509 6af\nafii57511 679\nafii57512 688\nafii57513 691\n" +
	"afii57514 6ba\nafii57519 6d2\nafii57534 6d5\nafii57636 20aa\nafii57645 5be\nafii57658 5c3\nafii57664 5d0\n" +
	"afii57665 5d1\nafii57666 5d2\nafii57667 5d3\nafii57668 5d4\nafii57669 5d5\nafii57670 5d6\nafii57671 5d7\n" +
	"afii57672 5d8\nafii57673 5d9\nafii57674 5da\nafii57675 5db\nafii57676 5dc\nafii57677 5dd\nafii57678 5de\n" +
	"afii57679 5df\nafii57680 5e0\nafii57681 5e1\nafii57682 5e2\nafii57683 5e3\nafii57684 5e4\nafii57685 5e5\n" +
	"afii57686 5e6\nafii57687 5e7\nafii57688 5e8\nafii57689 5e9\nafii57690 5ea\nafii57694 fb2a\nafii57695 fb2b\n" +
	"afii57700 fb4b\nafii57705 fb1f\nafii57716 5f0\nafii57717 5f1\nafii57718 5f2\nafii57723 fb35\nafii57793 5b4\n" +
	"afii57794 5b5\nafii57795 5b6\nafii57796 5bb\nafii57797 5b8\nafii57798 5b7\nafii57799 5b0\nafii57800 5b2\n" +
	"afii57801 5b1\nafii57802 5b3\nafii57803 5c2\nafii57804 5c1\nafii57806 5b9\nafii57807 5bc\nafii57839 5bd\n" +
	"afii57841 5bf\nafii57842 5c0\nafii57929 2bc\nafii61248 2105\nafii61289 2113\nafii61352 2116\nafii61573 202c\n" +
	"afii61574 202d\nafii61575 202e\nafii61664 200c\nafii63167 66d\nafii64937 2bd\nagujarati a85\nagurmukhi a05\n" +
	"ahiragana 3042\naibengali 990\naibopomofo 311e\naideva 910\naiecyrillic 4d5\naigujarati a90\naigurmukhi a10\n" +
	"aimatragurmukhi a48\nainarabic 639\nainfinalarabic feca\naininitialarabic fecb\nainmedialarabic fecc\n" +
	"ainvertedbreve 203\naivowelsignbengali 9c8\naivowelsigndeva 948\naivowelsigngujarati ac8\nakatakana 30a2\n" +
	"akatakanahalfwidth ff71\nakorean 314f\nalef 5d0\nalefarabic 627\nalefdageshhebrew fb30\naleffinalarabic fe8e\n" +
	"alefhamzaabovearabic 623\nalefhamzaabovefinalarabic fe84\nalefhamzabelowarabic 625\n" +
	"alefhamzabelowfinalarabic fe88\nalefhebrew 5d0\naleflamedhebrew fb4f\nalefmaddaabovearabic 622\n" +
	"alefmaddaabovefinalarabic fe82\nalefmaksuraarabic 649\nalefmaksurafinalarabic fef0\n" +
	"alefmaksurainitialarabic fef3\nalefmaksuramedialarabic fef4\nalefpatahhebrew fb2e\nalefqamatshebrew fb2f\n" +
	"allequal 224c\namonospace ff41\nampersandmonospace ff06\namsquare 33c2\nanbopomofo 3122\nangbopomofo 3124\n" +
	"angkhankhuthai e5a\nanglebracketleft 3008\nanglebracketleftvertical fe3f\nanglebracketright 3009\n" +
	"anglebracketrightvertical fe40\nangstrom 212b\nanudattadeva 952\nanusvarabengali 982\nanusvaradeva 902\n" +
	"anusvaragujarati a82\napaatosquare 3300\naparen 249c\napostrophearmenian 55a\napostrophemod 2bc\n" +
	"approaches 2250\napproxequalorimage 2252\napproximatelyequal 2245\naraeaekorean 318e\naraeakorean 318d\n" +
	"arc 2312\narighthalfring 1e9a\naringbelow 1e01\narrowdashdown 21e3\narrowdashleft 21e0\narrowdashright 21e2\n" +
	"arrowdashup 21e1\narrowdownleft 2199\narrowdownright 2198\narrowdownwhite 21e9\narrowheaddownmod 2c5\n" +
	"arrowheadleftmod 2c2\narrowheadrightmod 2c3\narrowheadupmod 2c4\narrowleftdbl 21d0\narrowleftdblstroke 21cd\n" +
	"arrowleftoverright 21c6\narrowleftwhite 21e6\narrowrightdblstroke 21cf\narrowrightheavy 279e\n" +
	"arrowrightoverleft 21c4\narrowrightwhite 21e8\narrowtableft 21e4\narrowtabright 21e5\narrowupdownbase 21a8\n" +
	"arrowupleft 2196\narrowupleftofdown 21c5\narrowupright 2197\narrowupwhite 21e7\nasciicircummonospace ff3e\n" +
	"asciitildemonospace ff5e\nascript 251\nascriptturned 252\nasmallhiragana 3041\nasmallkatakana 30a1\n" +
	"asmallkatakanahalfwidth ff67\nasteriskaltonearabic 66d\nasteriskarabic 66d\nasteriskmonospace ff0a\n" +
	"asterisksmall fe61\nasterism 2042\nasymptoticallyequal 2243\natmonospace ff20\natsmall fe6b\naturned 250\n" +
	"aubengali 994\naubopomofo 3120\naudeva 914\naugujarati a94\naugurmukhi a14\naulengthmarkbengali 9d7\n" +
	"aumatragurmukhi a4c\nauvowelsignbengali 9cc\nauvowelsigndeva 94c\nauvowelsigngujarati acc\navagrahadeva 93d\n" +
	"aybarmenian 561\nayin 5e2\nayinaltonehebrew fb20\nayinhebrew 5e2\nbabengali 9ac\nbackslashmonospace ff3c\n" +
	"badeva 92c\nbagujarati aac\nbagurmukhi a2c\nbahiragana 3070\nbahtthai e3f\nbakatakana 30d0\nbarmonospace ff5c\n" +
	"bbopomofo 3105\nbcircle 24d1\nbdotaccent 1e03\nbdotbelow 1e05\nbeamedsixteenthnotes 266c\nbecause 2235\n" +
	"becyrillic 431\nbeharabic 628\nbehfinalarabic fe90\nbehinitialarabic fe91\nbehiragana 3079\n" +
	"behmedialarabic fe92\nbehmeeminitialarabic fc9f\nbehmeemisolatedarabic fc08\nbehnoonfinalarabic fc6d\n" +
	"bekatakana 30d9\nbenarmenian 562\nbet 5d1\nbetasymbolgreek 3d0\nbetdagesh fb31\nbetdageshhebrew fb31\n" +
	"bethebrew 5d1\nbetrafehebrew fb4c\nbhabengali 9ad\nbhadeva 92d\nbhagujarati aad\nbhagurmukhi a2d\nbhook 253\n" +
	"bihiragana 3073\nbikatakana 30d3\nbilabialclick 298\nbindigurmukhi a02\nbirusquare 3331\nblackcircle 25cf\n" +
	"blackdiamond 25c6\nblackdownpointingtriangle 25bc\nblackleftpointingpointer 25c4\n" +
	"blackleftpointingtriangle 25c0\nblacklenticularbracketleft 3010\nblacklenticularbracketleftvertical fe3b\n" +
	"blacklenticularbracketright 3011\nblacklenticularbracketrightvertical fe3c\nblacklowerlefttriangle 25e3\n" +
	"blacklowerrighttriangle 25e2\nblackrectangle 25ac\nblackrightpointingpointer 25ba\n" +
	"blackrightpointingtriangle 25b6\nblacksmallsquare 25aa\nblacksmilingface 263b\nblacksquare 25a0\n" +
	"blackstar 2605\nblackupperlefttriangle 25e4\nblackupperrighttriangle 25e5\nblackuppointingsmalltriangle 25b4\n" +
	"blackuppointingtriangle 25b2\nblank 2423\nblinebelow 1e07\nbmonospace ff42\nbobaimaithai e1a\nbohiragana 307c\n" +
	"bokatakana 30dc\nbparen 249d\nbqsquare 33c3\nbraceleftmonospace ff5b\nbraceleftsmall fe5b\n" +
	"braceleftvertical fe37\nbracerightmonospace ff5d\nbracerightsmall fe5c\nbracerightvertical fe38\n" +
	"bracketleftmonospace ff3b\nbracketrightmonospace ff3d\nbrevebelowcmb 32e\nbrevecmb 306\n" +
	"breveinvertedbelowcmb 32f\nbreveinvertedcmb 311\nbreveinverteddoublecmb 361\nbridgebelowcmb 32a\n" +
	"bridgeinvertedbelowcmb 33a\nbstroke 180\nbtopbar 183\nbuhiragana 3076\nbukatakana 30d6\nbulletinverse 25d8\n" +
	"bulletoperator 2219\nbullseye 25ce\ncaarmenian 56e\ncabengali 99a\ncadeva 91a\ncagujarati a9a\ncagurmukhi a1a\n" +
	"calsquare 3388\ncandrabindubengali 981\ncandrabinducmb 310\ncandrabindudeva 901\ncandrabindugujarati a81\n" +
	"capslock 21ea\ncareof 2105\ncaronbelowcmb 32c\ncaroncmb 30c\ncbopomofo 3118\nccedillaacute 1e09\nccircle 24d2\n" +
	"ccurl 255\ncdot 10b\ncdsquare 33c5\ncedillacmb 327\ncentigrade 2103\ncentmonospace ffe0\nchaarmenian 579\n" +
	"chabengali 99b\nchadeva 91b\nchagujarati a9b\nchagurmukhi a1b\nchbopomofo 3114\ncheabkhasiancyrillic 4bd\n" +
	"checkmark 2713\nchecyrillic 447\nchedescenderabkhasiancyrillic 4bf\nchedescendercyrillic 4b7\n" +
	"chedieresiscyrillic 4f5\ncheharmenian 573\nchekhakassiancyrillic 4cc\ncheverticalstrokecyrillic 4b9\n" +
	"chieuchacirclekorean 3277\nchieuchaparenkorean 3217\nchieuchcirclekorean 3269\nchieuchkorean 314a\n" +
	"chieuchparenkorean 3209\nchochangthai e0a\nchochanthai e08\nchochingthai e09\nchochoethai e0c\nchook 188\n" +
	"cieucacirclekorean 3276\ncieucaparenkorean 3216\ncieuccirclekorean 3268\ncieuckorean 3148\n" +
	"cieucparenkorean 3208\ncieucuparenkorean 321c\ncircleot 2299\ncirclepostalmark 3036\n" +
	"circlewithlefthalfblack 25d0\ncirclewithrighthalfblack 25d1\ncircumflexbelowcmb 32d\ncircumflexcmb 302\n" +
	"clear 2327\nclickalveolar 1c2\nclickdental 1c0\nclicklateral 1c1\nclickretroflex 1c3\nclubsuitblack 2663\n" +
	"clubsuitwhite 2667\ncmcubedsquare 33a4\ncmonospace ff43\ncmsquaredsquare 33a0\ncoarmenian 581\n" +
	"colonmonetary 20a1\ncolonmonospace ff1a\ncolonsign 20a1\ncolonsmall fe55\ncolontriangularhalfmod 2d1\n" +
	"colontriangularmod 2d0\ncommaabovecmb 313\ncommaaboverightcmb 315\ncommaarabic 60c\ncommaarmenian 55d\n" +
	"commamonospace ff0c\ncommareversedabovecmb 314\ncommareversedmod 2bd\ncommasmall fe50\ncommaturnedabovecmb 312\n" +
	"commaturnedmod 2bb\ncompass 263c\ncontourintegral 222e\ncontrol 2303\ncontrolACK 6\ncontrolBEL 7\ncontrolBS 8\n" +
	"controlCAN 18\ncontrolCR d\ncontrolDC1 11\ncontrolDC2 12\ncontrolDC3 13\ncontrolDC4 14\ncontrolDEL 7f\n" +
	"controlDLE 10\ncontrolEM 19\ncontrolENQ 5\ncontrolEOT 4\ncontrolESC 1b\ncontrolETB 17\ncontrolETX 3\n" +
	"controlFF c\ncontrolFS 1c\ncontrolGS 1d\ncontrolHT 9\ncontrolLF a\ncontrolNAK 15\ncontrolRS 1e\ncontrolSI f\n" +
	"controlSO e\ncontrolSOT 2\ncontrolSTX 1\ncontrolSUB 1a\ncontrolSYN 16\ncontrolUS 1f\ncontrolVT b\n" +
	"cornerbracketleft 300c\ncornerbracketlefthalfwidth ff62\ncornerbracketleftvertical fe41\n" +
	"cornerbracketright 300d\ncornerbracketrighthalfwidth ff63\ncornerbracketrightvertical fe42\n" +
	"corporationsquare 337f\ncosquare 33c7\ncoverkgsquare 33c6\ncparen 249e\ncruzeiro 20a2\ncstretched 297\n" +
	"curlyand 22cf\ncurlyor 22ce\ndaarmenian 564\ndabengali 9a6\ndadarabic 636\ndadeva 926\ndadfinalarabic febe\n" +
	"dadinitialarabic febf\ndadmedialarabic fec0\ndagesh 5bc\ndageshhebrew 5bc\ndagujarati aa6\ndagurmukhi a26\n" +
	"dahiragana 3060\ndakatakana 30c0\ndalarabic 62f\ndalet 5d3\ndaletdagesh fb33\ndaletdageshhebrew fb33\n" +
	"dalethebrew 5d3\ndalfinalarabic feaa\ndammaarabic 64f\ndammalowarabic 64f\ndammatanaltonearabic 64c\n" +
	"dammatanarabic 64c\ndanda 964\ndargahebrew 5a7\ndargalefthebrew 5a7\ndasiapneumatacyrilliccmb 485\n" +
	"dblanglebracketleft 300a\ndblanglebracketleftvertical fe3d\ndblanglebracketright 300b\n" +
	"dblanglebracketrightvertical fe3e\ndblarchinvertedbelowcmb 32b\ndblarrowleft 21d4\ndblarrowright 21d2\n" +
	"dbldanda 965\ndblgravecmb 30f\ndblintegral 222c\ndbllowline 2017\ndbllowlinecmb 333\ndbloverlinecmb 33f\n" +
	"dblprimemod 2ba\ndblverticalbar 2016\ndblverticallineabovecmb 30e\ndbopomofo 3109\ndbsquare 33c8\n" +
	"dcedilla 1e11\ndcircle 24d3\ndcircumflexbelow 1e13\nddabengali 9a1\nddadeva 921\nddagujarati aa1\n" +
	"ddagurmukhi a21\nddalarabic 688\nddalfinalarabic fb89\ndddhadeva 95c\nddhabengali 9a2\nddhadeva 922\n" +
	"ddhagujarati aa2\nddhagurmukhi a22\nddotaccent 1e0b\nddotbelow 1e0d\ndecimalseparatorarabic 66b\n" +
	"decimalseparatorpersian 66b\ndecyrillic 434\ndehihebrew 5ad\ndehiragana 3067\ndeicoptic 3ef\ndekatakana 30c7\n" +
	"deleteleft 232b\ndeleteright 2326\ndeltaturned 18d\ndenominatorminusonenumeratorbengali 9f8\ndezh 2a4\n" +
	"dhabengali 9a7\ndhadeva 927\ndhagujarati aa7\ndhagurmukhi a27\ndhook 257\ndialytikatonos 385\n" +
	"dialytikatonoscmb 344\ndiamondsuitwhite 2662\ndieresisbelowcmb 324\ndieresiscmb 308\ndihiragana 3062\n" +
	"dikatakana 30c2\ndittomark 3003\ndivides 2223\ndivisionslash 2215\ndjecyrillic 452\ndlinebelow 1e0f\n" +
	"dlsquare 3397\ndmacron 111\ndmonospace ff44\ndochadathai e0e\ndodekthai e14\ndohiragana 3069\ndokatakana 30c9\n" +
	"dollarmonospace ff04\ndollarsmall fe69\ndorusquare 3326\ndotaccentcmb 307\ndotbelowcmb 323\ndotkatakana 30fb\n" +
	"dotlessjstrokehook 284\ndottedcircle 25cc\ndoubleyodpatah fb1f\ndoubleyodpatahhebrew fb1f\n" +
	"downtackbelowcmb 31e\ndowntackmod 2d5\ndparen 249f\ndtail 256\ndtopbar 18c\nduhiragana 3065\ndukatakana 30c5\n" +
	"dz 1f3\ndzaltone 2a3\ndzcaron 1c6\ndzcurl 2a5\ndzeabkhasiancyrillic 4e1\ndzecyrillic 455\ndzhecyrillic 45f\n" +
	"earth 2641\nebengali 98f\nebopomofo 311c\necandradeva 90d\necandragujarati a8d\necandravowelsigndeva 945\n" +
	"ecandravowelsigngujarati ac5\necedillabreve 1e1d\necharmenian 565\nechyiwnarmenian 587\necircle 24d4\n" +
	"ecircumflexbelow 1e19\necyrillic 454\nedblgrave 205\nedeva 90f\nedot 117\neegurmukhi a0f\neematragurmukhi a47\n" +
	"efcyrillic 444\negujarati a8f\neharmenian 567\nehbopomofo 311d\nehiragana 3048\neibopomofo 311f\n" +
	"eightarabic 668\neightbengali 9ee\neightcircle 2467\neightcircleinversesansserif 2791\neightdeva 96e\n" +
	"eighteencircle 2471\neighteenparen 2485\neighteenperiod 2499\neightgujarati aee\neightgurmukhi a6e\n" +
	"eighthackarabic 668\neighthangzhou 3028\neighthnotebeamed 266b\neightideographicparen 3227\neightinferior 2088\n" +
	"eightmonospace ff18\neightparen 247b\neightperiod 248f\neightpersian 6f8\neightroman 2177\neightsuperior 2078\n" +
	"eightthai e58\neinvertedbreve 207\neiotifiedcyrillic 465\nekatakana 30a8\nekatakanahalfwidth ff74\n" +
	"ekonkargurmukhi a74\nekorean 3154\nelcyrillic 43b\nelevencircle 246a\nelevenparen 247e\nelevenperiod 2492\n" +
	"elevenroman 217a\nellipsisvertical 22ee\nemacronacute 1e17\nemacrongrave 1e15\nemcyrillic 43c\n" +
	"emdashvertical fe31\nemonospace ff45\nemphasismarkarmenian 55b\nenbopomofo 3123\nencyrillic 43d\n" +
	"endashvertical fe32\nendescendercyrillic 4a3\nengbopomofo 3125\nenghecyrillic 4a5\nenhookcyrillic 4c8\n" +
	"enspace 2002\neokorean 3153\neopen 25b\neopenclosed 29a\neopenreversed 25c\neopenreversedclosed 25e\n" +
	"eopenreversedhook 25d\neparen 24a0\nequalmonospace ff1d\nequalsmall fe66\nequalsuperior 207c\nerbopomofo 3126\n" +
	"ercyrillic 440\nereversed 258\nereversedcyrillic 44d\nescyrillic 441\nesdescendercyrillic 4ab\nesh 283\n" +
	"eshcurl 286\neshortdeva 90e\neshortvowelsigndeva 946\neshreversedloop 1aa\neshsquatreversed 285\n" +
	"esmallhiragana 3047\nesmallkatakana 30a7\nesmallkatakanahalfwidth ff6a\netarmenian 568\netildebelow 1e1b\n" +
	"etnahtafoukhhebrew 591\netnahtafoukhlefthebrew 591\netnahtahebrew 591\netnahtalefthebrew 591\neturned 1dd\n" +
	"eukorean 3161\neuro 20ac\nevowelsignbengali 9c7\nevowelsigndeva 947\nevowelsigngujarati ac7\n" +
	"exclamarmenian 55c\nexclammonospace ff01\nezh 292\nezhcaron 1ef\nezhcurl 293\nezhreversed 1b9\nezhtail 1ba\n" +
	"fadeva 95e\nfagurmukhi a5e\nfahrenheit 2109\nfathaarabic 64e\nfathalowarabic 64e\nfathatanarabic 64b\n" +
	"fbopomofo 3108\nfcircle 24d5\nfdotaccent 1e1f\nfeharabic 641\nfeharmenian 586\nfehfinalarabic fed2\n" +
	"fehinitialarabic fed3\nfehmedialarabic fed4\nfeicoptic 3e5\nff fb00\nffi fb03\nffl fb04\nfifteencircle 246e\n" +
	"fifteenparen 2482\nfifteenperiod 2496\nfiguredash 2012\nfinalkaf 5da\nfinalkafdagesh fb3a\n" +
	"finalkafdageshhebrew fb3a\nfinalkafhebrew 5da\nfinalmem 5dd\nfinalmemhebrew 5dd\nfinalnun 5df\n" +
	"finalnunhebrew 5df\nfinalpe 5e3\nfinalpehebrew 5e3\nfinaltsadi 5e5\nfinaltsadihebrew 5e5\nfirsttonechinese 2c9\n" +
	"fisheye 25c9\nfitacyrillic 473\nfivearabic 665\nfivebengali 9eb\nfivecircle 2464\n" +
	"fivecircleinversesansserif 278e\nfivedeva 96b\nfivegujarati aeb\nfivegurmukhi a6b\nfivehackarabic 665\n" +
	"fivehangzhou 3025\nfiveideographicparen 3224\nfiveinferior 2085\nfivemonospace ff15\nfiveparen 2478\n" +
	"fiveperiod 248c\nfivepersian 6f5\nfiveroman 2174\nfivesuperior 2075\nfivethai e55\nfmonospace ff46\n" +
	"fmsquare 3399\nfofanthai e1f\nfofathai e1d\nfongmanthai e4f\nforall 2200\nfourarabic 664\nfourbengali 9ea\n" +
	"fourcircle 2463\nfourcircleinversesansserif 278d\nfourdeva 96a\nfourgujarati aea\nfourgurmukhi a6a\n" +
	"fourhackarabic 664\nfourhangzhou 3024\nfourideographicparen 3223\nfourinferior 2084\nfourmonospace ff14\n" +
	"fournumeratorbengali 9f7\nfourparen 2477\nfourperiod 248b\nfourpersian 6f4\nfourroman 2173\nfoursuperior 2074\n" +
	"fourteencircle 246d\nfourteenparen 2481\nfourteenperiod 2495\nfourthai e54\nfourthtonechinese 2cb\nfparen 24a1\n" +
	"gabengali 997\ngacute 1f5\ngadeva 917\ngafarabic 6af\ngaffinalarabic fb93\ngafinitialarabic fb94\n" +
	"gafmedialarabic fb95\ngagujarati a97\ngagurmukhi a17\ngahiragana 304c\ngakatakana 30ac\ngammalatinsmall 263\n" +
	"gammasuperior 2e0\ngangiacoptic 3eb\ngbopomofo 310d\ngcaron 1e7\ngcedilla 123\ngcircle 24d6\ngdot 121\n" +
	"gecyrillic 433\ngehiragana 3052\ngekatakana 30b2\ngeometricallyequal 2251\ngereshaccenthebrew 59c\n" +
	"gereshhebrew 5f3\ngereshmuqdamhebrew 59d\ngershayimaccenthebrew 59e\ngershayimhebrew 5f4\ngetamark 3013\n" +
	"ghabengali 998\nghadarmenian 572\nghadeva 918\nghagujarati a98\nghagurmukhi a18\nghainarabic 63a\n" +
	"ghainfinalarabic fece\nghaininitialarabic fecf\nghainmedialarabic fed0\nghemiddlehookcyrillic 495\n" +
	"ghestrokecyrillic 493\ngheupturncyrillic 491\nghhadeva 95a\nghhagurmukhi a5a\nghook 260\nghzsquare 3393\n" +
	"gihiragana 304e\ngikatakana 30ae\ngimarmenian 563\ngimel 5d2\ngimeldagesh fb32\ngimeldageshhebrew fb32\n" +
	"gimelhebrew 5d2\ngjecyrillic 453\nglottalinvertedstroke 1be\nglottalstop 294\nglottalstopinverted 296\n" +
	"glottalstopmod 2c0\nglottalstopreversed 295\nglottalstopreversedmod 2c1\nglottalstopreversedsuperior 2e4\n" +
	"glottalstopstroke 2a1\nglottalstopstrokereversed 2a2\ngmacron 1e21\ngmonospace ff47\ngohiragana 3054\n" +
	"gokatakana 30b4\ngparen 24a2\ngpasquare 33ac\ngravebelowcmb 316\ngravecmb 300\ngravedeva 953\ngravelowmod 2ce\n" +
	"gravemonospace ff40\ngravetonecmb 340\ngreaterequalorless 22db\ngreatermonospace ff1e\n" +
	"greaterorequivalent 2273\ngreaterorless 2277\ngreateroverequal 2267\ngreatersmall fe65\ngscript 261\n" +
	"gstroke 1e5\nguhiragana 3050\ngukatakana 30b0\nguramusquare 3318\ngysquare 33c9\nhaabkhasiancyrillic 4a9\n" +
	"haaltonearabic 6c1\nhabengali 9b9\nhadescendercyrillic 4b3\nhadeva 939\nhagujarati ab9\nhagurmukhi a39\n" +
	"haharabic 62d\nhahfinalarabic fea2\nhahinitialarabic fea3\nhahiragana 306f\nhahmedialarabic fea4\n" +
	"haitusquare 332a\nhakatakana 30cf\nhakatakanahalfwidth ff8a\nhalantgurmukhi a4d\nhamzaarabic 621\n" +
	"hamzalowarabic 621\nhangulfiller 3164\nhardsigncyrillic 44a\nharpoonleftbarbup 21bc\nharpoonrightbarbup 21c0\n" +
	"hasquare 33ca\nhatafpatah 5b2\nhatafpatah16 5b2\nhatafpatah23 5b2\nhatafpatah2f 5b2\nhatafpatahhebrew 5b2\n" +
	"hatafpatahnarrowhebrew 5b2\nhatafpatahquarterhebrew 5b2\nhatafpatahwidehebrew 5b2\nhatafqamats 5b3\n" +
	"hatafqamats1b 5b3\nhatafqamats28 5b3\nhatafqamats34 5b3\nhatafqamatshebrew 5b3\nhatafqamatsnarrowhebrew 5b3\n" +
	"hatafqamatsquarterhebrew 5b3\nhatafqamatswidehebrew 5b3\nhatafsegol 5b1\nhatafsegol17 5b1\nhatafsegol24 5b1\n" +
	"hatafsegol30 5b1\nhatafsegolhebrew 5b1\nhatafsegolnarrowhebrew 5b1\nhatafsegolquarterhebrew 5b1\n" +
	"hatafsegolwidehebrew 5b1\nhbopomofo 310f\nhbrevebelow 1e2b\nhcedilla 1e29\nhcircle 24d7\nhdieresis 1e27\n" +
	"hdotaccent 1e23\nhdotbelow 1e25\nhe 5d4\nheartsuitblack 2665\nheartsuitwhite 2661\nhedagesh fb34\n" +
	"hedageshhebrew fb34\nhehaltonearabic 6c1\nheharabic 647\nhehebrew 5d4\nhehfinalaltonearabic fba7\n" +
	"hehfinalalttwoarabic feea\nhehfinalarabic feea\nhehhamzaabovefinalarabic fba5\n" +
	"hehhamzaaboveisolatedarabic fba4\nhehinitialaltonearabic fba8\nhehinitialarabic feeb\nhehiragana 3078\n" +
	"hehmedialaltonearabic fba9\nhehmedialarabic feec\nheiseierasquare 337b\nhekatakana 30d8\n" +
	"hekatakanahalfwidth ff8d\nhekutaarusquare 3336\nhenghook 267\nherutusquare 3339\nhet 5d7\nhethebrew 5d7\n" +
	"hhook 266\nhhooksuperior 2b1\nhieuhacirclekorean 327b\nhieuhaparenkorean 321b\nhieuhcirclekorean 326d\n" +
	"hieuhkorean 314e\nhieuhparenkorean 320d\nhihiragana 3072\nhikatakana 30d2\nhikatakanahalfwidth ff8b\nhiriq 5b4\n" +
	"hiriq14 5b4\nhiriq21 5b4\nhiriq2d 5b4\nhiriqhebrew 5b4\nhiriqnarrowhebrew 5b4\nhiriqquarterhebrew 5b4\n" +
	"hiriqwidehebrew 5b4\nhlinebelow 1e96\nhmonospace ff48\nhoarmenian 570\nhohipthai e2b\nhohiragana 307b\n" +
	"hokatakana 30db\nhokatakanahalfwidth ff8e\nholam 5b9\nholam19 5b9\nholam26 5b9\nholam32 5b9\nholamhebrew 5b9\n" +
	"holamnarrowhebrew 5b9\nholamquarterhebrew 5b9\nholamwidehebrew 5b9\nhonokhukthai e2e\nhookcmb 309\n" +
	"hookpalatalizedbelowcmb 321\nhookretroflexbelowcmb 322\nhoonsquare 3342\nhoricoptic 3e9\nhorizontalbar 2015\n" +
	"horncmb 31b\nhotsprings 2668\nhparen 24a3\nhsuperior 2b0\nhturned 265\nhuhiragana 3075\nhuiitosquare 3333\n" +
	"hukatakana 30d5\nhukatakanahalfwidth ff8c\nhungarumlautcmb 30b\nhv 195\nhyphenmonospace ff0d\nhyphensmall fe63\n" +
	"hyphentwo 2010\niacyrillic 44f\nibengali 987\nibopomofo 3127\nicaron 1d0\nicircle 24d8\nicyrillic 456\n" +
	"idblgrave 209\nideographearthcircle 328f\nideographfirecircle 328b\nideographicallianceparen 323f\n" +
	"ideographiccallparen 323a\nideographiccentrecircle 32a5\nideographicclose 3006\nideographiccomma 3001\n" +
	"ideographiccommaleft ff64\nideographiccongratulationparen 3237\nideographiccorrectcircle 32a3\n" +
	"ideographicearthparen 322f\nideographicenterpriseparen 323d\nideographicexcellentcircle 329d\n" +
	"ideographicfestivalparen 3240\nideographicfinancialcircle 3296\nideographicfinancialparen 3236\n" +
	"ideographicfireparen 322b\nideographichaveparen 3232\nideographichighcircle 32a4\n" +
	"ideographiciterationmark 3005\nideographiclaborcircle 3298\nideographiclaborparen 3238\n" +
	"ideographicleftcircle 32a7\nideographiclowcircle 32a6\nideographicmedicinecircle 32a9\n" +
	"ideographicmetalparen 322e\nideographicmoonparen 322a\nideographicnameparen 3234\nideographicperiod 3002\n" +
	"ideographicprintcircle 329e\nideographicreachparen 3243\nideographicrepresentparen 3239\n" +
	"ideographicresourceparen 323e\nideographicrightcircle 32a8\nideographicsecretcircle 3299\n" +
	"ideographicselfparen 3242\nideographicsocietyparen 3233\nideographicspace 3000\nideographicspecialparen 3235\n" +
	"ideographicstockparen 3231\nideographicstudyparen 323b\nideographicsunparen 3230\n" +
	"ideographicsuperviseparen 323c\nideographicwaterparen 322c\nideographicwoodparen 322d\nideographiczero 3007\n" +
	"ideographmetalcircle 328e\nideographmooncircle 328a\nideographnamecircle 3294\nideographsuncircle 3290\n" +
	"ideographwatercircle 328c\nideographwoodcircle 328d\nideva 907\nidieresisacute 1e2f\nidieresiscyrillic 4e5\n" +
	"iebrevecyrillic 4d7\niecyrillic 435\nieungacirclekorean 3275\nieungaparenkorean 3215\nieungcirclekorean 3267\n" +
	"ieungkorean 3147\nieungparenkorean 3207\nigujarati a87\nigurmukhi a07\nihiragana 3044\niibengali 988\n" +
	"iicyrillic 438\niideva 908\niigujarati a88\niigurmukhi a08\niimatragurmukhi a40\niinvertedbreve 20b\n" +
	"iishortcyrillic 439\niivowelsignbengali 9c0\niivowelsigndeva 940\niivowelsigngujarati ac0\nikatakana 30a4\n" +
	"ikatakanahalfwidth ff72\nikorean 3163\nilde 2dc\niluyhebrew 5ac\nimacroncyrillic 4e3\n" +
	"imageorapproximatelyequal 2253\nimatragurmukhi a3f\nimonospace ff49\nincrement 2206\niniarmenian 56b\n" +
	"integralbottom 2321\nintegraltop 2320\nintisquare 3305\niocyrillic 451\niotalatin 269\niparen 24a4\n" +
	"irigurmukhi a72\nismallhiragana 3043\nismallkatakana 30a3\nismallkatakanahalfwidth ff68\nissharbengali 9fa\n" +
	"istroke 268\niterationhiragana 309d\niterationkatakana 30fd\nitildebelow 1e2d\niubopomofo 3129\niucyrillic 44e\n" +
	"ivowelsignbengali 9bf\nivowelsigndeva 93f\nivowelsigngujarati abf\nizhitsacyrillic 475\n" +
	"izhitsadblgravecyrillic 477\njaarmenian 571\njabengali 99c\njadeva 91c\njagujarati a9c\njagurmukhi a1c\n" +
	"jbopomofo 3110\njcaron 1f0\njcircle 24d9\njcrossedtail 29d\njdotlessstroke 25f\njecyrillic 458\njeemarabic 62c\n" +
	"jeemfinalarabic fe9e\njeeminitialarabic fe9f\njeemmedialarabic fea0\njeharabic 698\njehfinalarabic fb8b\n" +
	"jhabengali 99d\njhadeva 91d\njhagujarati a9d\njhagurmukhi a1d\njheharmenian 57b\njis 3004\njmonospace ff4a\n" +
	"jparen 24a5\njsuperior 2b2\nkabashkircyrillic 4a1\nkabengali 995\nkacute 1e31\nkacyrillic 43a\n" +
	"kadescendercyrillic 49b\nkadeva 915\nkaf 5db\nkafarabic 643\nkafdagesh fb3b\nkafdageshhebrew fb3b\n" +
	"kaffinalarabic feda\nkafhebrew 5db\nkafinitialarabic fedb\nkafmedialarabic fedc\nkafrafehebrew fb4d\n" +
	"kagujarati a95\nkagurmukhi a15\nkahiragana 304b\nkahookcyrillic 4c4\nkakatakana 30ab\nkakatakanahalfwidth ff76\n" +
	"kappasymbolgreek 3f0\nkapyeounmieumkorean 3171\nkapyeounphieuphkorean 3184\nkapyeounpieupkorean 3178\n" +
	"kapyeounssangpieupkorean 3179\nkaroriisquare 330d\nkashidaautoarabic 640\nkashidaautonosidebearingarabic 640\n" +
	"kasmallkatakana 30f5\nkasquare 3384\nkasraarabic 650\nkasratanarabic 64d\nkastrokecyrillic 49f\n" +
	"katahiraprolongmarkhalfwidth ff70\nkaverticalstrokecyrillic 49d\nkbopomofo 310e\nkcalsquare 3389\nkcaron 1e9\n" +
	"kcedilla 137\nkcircle 24da\nkdotbelow 1e33\nkeharmenian 584\nkehiragana 3051\nkekatakana 30b1\n" +
	"kekatakanahalfwidth ff79\nkenarmenian 56f\nkesmallkatakana 30f6\nkhabengali 996\nkhacyrillic 445\nkhadeva 916\n" +
	"khagujarati a96\nkhagurmukhi a16\nkhaharabic 62e\nkhahfinalarabic fea6\nkhahinitialarabic fea7\n" +
	"khahmedialarabic fea8\nkheicoptic 3e7\nkhhadeva 959\nkhhagurmukhi a59\nkhieukhacirclekorean 3278\n" +
	"khieukhaparenkorean 3218\nkhieukhcirclekorean 326a\nkhieukhkorean 314b\nkhieukhparenkorean 320a\n" +
	"khokhaithai e02\nkhokhonthai e05\nkhokhuatthai e03\nkhokhwaithai e04\nkhomutthai e5b\nkhook 199\n" +
	"khorakhangthai e06\nkhzsquare 3391\nkihiragana 304d\nkikatakana 30ad\nkikatakanahalfwidth ff77\n" +
	"kiroguramusquare 3315\nkiromeetorusquare 3316\nkirosquare 3314\nkiyeokacirclekorean 326e\n" +
	"kiyeokaparenkorean 320e\nkiyeokcirclekorean 3260\nkiyeokkorean 3131\nkiyeokparenkorean 3200\n" +
	"kiyeoksioskorean 3133\nkjecyrillic 45c\nklinebelow 1e35\nklsquare 3398\nkmcubedsquare 33a6\nkmonospace ff4b\n" +
	"kmsquaredsquare 33a2\nkohiragana 3053\nkohmsquare 33c0\nkokaithai e01\nkokatakana 30b3\n" +
	"kokatakanahalfwidth ff7a\nkooposquare 331e\nkoppacyrillic 481\nkoreanstandardsymbol 327f\nkoroniscmb 343\n" +
	"kparen 24a6\nkpasquare 33aa\nksicyrillic 46f\nktsquare 33cf\nkturned 29e\nkuhiragana 304f\nkukatakana 30af\n" +
	"kukatakanahalfwidth ff78\nkvsquare 33b8\nkwsquare 33be\nlabengali 9b2\nladeva 932\nlagujarati ab2\n" +
	"lagurmukhi a32\nlakkhangyaothai e45\nlamaleffinalarabic fefc\nlamalefhamzaabovefinalarabic fef8\n" +
	"lamalefhamzaaboveisolatedarabic fef7\nlamalefhamzabelowfinalarabic fefa\nlamalefhamzabelowisolatedarabic fef9\n" +
	"lamalefisolatedarabic fefb\nlamalefmaddaabovefinalarabic fef6\nlamalefmaddaaboveisolatedarabic fef5\n" +
	"lamarabic 644\nlambdastroke 19b\nlamed 5dc\nlameddagesh fb3c\nlameddageshhebrew fb3c\nlamedhebrew 5dc\n" +
	"lamfinalarabic fede\nlamhahinitialarabic fcca\nlaminitialarabic fedf\nlamjeeminitialarabic fcc9\n" +
	"lamkhahinitialarabic fccb\nlamlamhehisolatedarabic fdf2\nlammedialarabic fee0\nlammeemhahinitialarabic fd88\n" +
	"lammeeminitialarabic fccc\nlargecircle 25ef\nlbar 19a\nlbelt 26c\nlbopomofo 310c\nlcedilla 13c\nlcircle 24db\n" +
	"lcircumflexbelow 1e3d\nldotaccent 140\nldotbelow 1e37\nldotbelowmacron 1e39\nleftangleabovecmb 31a\n" +
	"lefttackbelowcmb 318\nlessequalorgreater 22da\nlessmonospace ff1c\nlessorequivalent 2272\nlessorgreater 2276\n" +
	"lessoverequal 2266\nlesssmall fe64\nlezh 26e\nlhookretroflex 26d\nliwnarmenian 56c\nlj 1c9\nljecyrillic 459\n" +
	"lladeva 933\nllagujarati ab3\nllinebelow 1e3b\nllladeva 934\nllvocalicbengali 9e1\nllvocalicdeva 961\n" +
	"llvocalicvowelsignbengali 9e3\nllvocalicvowelsigndeva 963\nlmiddletilde 26b\nlmonospace ff4c\nlmsquare 33d0\n" +
	"lochulathai e2c\nlogicalnotreversed 2310\nlolingthai e25\nlowlinecenterline fe4e\nlowlinecmb 332\n" +
	"lowlinedashed fe4d\nlparen 24a7\nlsquare 2113\nluthai e26\nlvocalicbengali 98c\nlvocalicdeva 90c\n" +
	"lvocalicvowelsignbengali 9e2\nlvocalicvowelsigndeva 962\nlxsquare 33d3\nmabengali 9ae\nmacronbelowcmb 331\n" +
	"macroncmb 304\nmacronlowmod 2cd\nmacronmonospace ffe3\nmacute 1e3f\nmadeva 92e\nmagujarati aae\nmagurmukhi a2e\n" +
	"mahapakhhebrew 5a4\nmahapakhlefthebrew 5a4\nmahiragana 307e\nmaichattawathai e4b\nmaiekthai e48\n" +
	"maihanakatthai e31\nmaitaikhuthai e47\nmaithothai e49\nmaitrithai e4a\nmaiyamokthai e46\nmakatakana 30de\n" +
	"makatakanahalfwidth ff8f\nmansyonsquare 3347\nmaqafhebrew 5be\nmars 2642\nmasoracirclehebrew 5af\n" +
	"masquare 3383\nmbopomofo 3107\nmbsquare 33d4\nmcircle 24dc\nmcubedsquare 33a5\nmdotaccent 1e41\nmdotbelow 1e43\n" +
	"meemarabic 645\nmeemfinalarabic fee2\nmeeminitialarabic fee3\nmeemmedialarabic fee4\n" +
	"meemmeeminitialarabic fcd1\nmeemmeemisolatedarabic fc48\nmeetorusquare 334d\nmehiragana 3081\n" +
	"meizierasquare 337e\nmekatakana 30e1\nmekatakanahalfwidth ff92\nmem 5de\nmemdagesh fb3e\nmemdageshhebrew fb3e\n" +
	"memhebrew 5de\nmenarmenian 574\nmerkhahebrew 5a5\nmerkhakefulahebrew 5a6\nmerkhakefulalefthebrew 5a6\n" +
	"merkhalefthebrew 5a5\nmhook 271\nmhzsquare 3392\nmiddledotkatakanahalfwidth ff65\nmiddot b7\n" +
	"mieumacirclekorean 3272\nmieumaparenkorean 3212\nmieumcirclekorean 3264\nmieumkorean 3141\n" +
	"mieumpansioskorean 3170\nmieumparenkorean 3204\nmieumpieupkorean 316e\nmieumsioskorean 316f\nmihiragana 307f\n" +
	"mikatakana 30df\nmikatakanahalfwidth ff90\nminusbelowcmb 320\nminuscircle 2296\nminusmod 2d7\nminusplus 2213\n" +
	"miribaarusquare 334a\nmirisquare 3349\nmlonglegturned 270\nmlsquare 3396\nmmcubedsquare 33a3\nmmonospace ff4d\n" +
	"mmsquaredsquare 339f\nmohiragana 3082\nmohmsquare 33c1\nmokatakana 30e2\nmokatakanahalfwidth ff93\n" +
	"molsquare 33d6\nmomathai e21\nmoverssquare 33a7\nmoverssquaredsquare 33a8\nmparen 24a8\nmpasquare 33ab\n" +
	"mssquare 33b3\nmturned 26f\nmu1 b5\nmuasquare 3382\nmuchgreater 226b\nmuchless 226a\nmufsquare 338c\n" +
	"mugreek 3bc\nmugsquare 338d\nmuhiragana 3080\nmukatakana 30e0\nmukatakanahalfwidth ff91\nmulsquare 3395\n" +
	"mumsquare 339b\nmunahhebrew 5a3\nmunahlefthebrew 5a3\nmusicflatsign 266d\nmusicsharpsign 266f\nmussquare 33b2\n" +
	"muvsquare 33b6\nmuwsquare 33bc\nmvmegasquare 33b9\nmvsquare 33b7\nmwmegasquare 33bf\nmwsquare 33bd\n" +
	"nabengali 9a8\nnabla 2207\nnadeva 928\nnagujarati aa8\nnagurmukhi a28\nnahiragana 306a\nnakatakana 30ca\n" +
	"nakatakanahalfwidth ff85\nnasquare 3381\nnbopomofo 310b\nncedilla 146\nncircle 24dd\nncircumflexbelow 1e4b\n" +
	"ndotaccent 1e45\nndotbelow 1e47\nnehiragana 306d\nnekatakana 30cd\nnekatakanahalfwidth ff88\n" +
	"newsheqelsign 20aa\nnfsquare 338b\nngabengali 999\nngadeva 919\nngagujarati a99\nngagurmukhi a19\n" +
	"ngonguthai e07\nnhiragana 3093\nnhookleft 272\nnhookretroflex 273\nnieunacirclekorean 326f\n" +
	"nieunaparenkorean 320f\nnieuncieuckorean 3135\nnieuncirclekorean 3261\nnieunhieuhkorean 3136\nnieunkorean 3134\n" +
	"nieunpansioskorean 3168\nnieunparenkorean 3201\nnieunsioskorean 3167\nnieuntikeutkorean 3166\nnihiragana 306b\n" +
	"nikatakana 30cb\nnikatakanahalfwidth ff86\nnikhahitthai e4d\nninearabic 669\nninebengali 9ef\nninecircle 2468\n" +
	"ninecircleinversesansserif 2792\nninedeva 96f\nninegujarati aef\nninegurmukhi a6f\nninehackarabic 669\n" +
	"ninehangzhou 3029\nnineideographicparen 3228\nnineinferior 2089\nninemonospace ff19\nnineparen 247c\n" +
	"nineperiod 2490\nninepersian 6f9\nnineroman 2178\nninesuperior 2079\nnineteencircle 2472\nnineteenparen 2486\n" +
	"nineteenperiod 249a\nninethai e59\nnj 1cc\nnjecyrillic 45a\nnkatakana 30f3\nnkatakanahalfwidth ff9d\n" +
	"nlegrightlong 19e\nnlinebelow 1e49\nnmonospace ff4e\nnmsquare 339a\nnnabengali 9a3\nnnadeva 923\n" +
	"nnagujarati aa3\nnnagurmukhi a23\nnnnadeva 929\nnohiragana 306e\nnokatakana 30ce\nnokatakanahalfwidth ff89\n" +
	"nonbreakingspace a0\nnonenthai e13\nnonuthai e19\nnoonarabic 646\nnoonfinalarabic fee6\nnoonghunnaarabic 6ba\n" +
	"noonghunnafinalarabic fb9f\nnooninitialarabic fee7\nnoonjeeminitialarabic fcd2\nnoonjeemisolatedarabic fc4b\n" +
	"noonmedialarabic fee8\nnoonmeeminitialarabic fcd5\nnoonmeemisolatedarabic fc4e\nnoonnoonfinalarabic fc8d\n" +
	"notcontains 220c\nnotelementof 2209\nnotgreater 226f\nnotgreaternorequal 2271\nnotgreaternorless 2279\n" +
	"notidentical 2262\nnotless 226e\nnotlessnorequal 2270\nnotparallel 2226\nnotprecedes 2280\nnotsucceeds 2281\n" +
	"notsuperset 2285\nnowarmenian 576\nnparen 24a9\nnssquare 33b1\nnuhiragana 306c\nnukatakana 30cc\n" +
	"nukatakanahalfwidth ff87\nnuktabengali 9bc\nnuktadeva 93c\nnuktagujarati abc\nnuktagurmukhi a3c\n" +
	"numbersignmonospace ff03\nnumbersignsmall fe5f\nnumeralsigngreek 374\nnumeralsignlowergreek 375\nnumero 2116\n" +
	"nun 5e0\nnundagesh fb40\nnundageshhebrew fb40\nnunhebrew 5e0\nnvsquare 33b5\nnwsquare 33bb\nnyabengali 99e\n" +
	"nyadeva 91e\nnyagujarati a9e\nnyagurmukhi a1e\noangthai e2d\nobarred 275\nobarredcyrillic 4e9\n" +
	"obarreddieresiscyrillic 4eb\nobengali 993\nobopomofo 311b\nocandradeva 911\nocandragujarati a91\n" +
	"ocandravowelsigndeva 949\nocandravowelsigngujarati ac9\nocaron 1d2\nocircle 24de\nocyrillic 43e\nodblacute 151\n" +
	"odblgrave 20d\nodeva 913\nodieresiscyrillic 4e7\noekorean 315a\nogonekcmb 328\nogujarati a93\noharmenian 585\n" +
	"ohiragana 304a\noi 1a3\noinvertedbreve 20f\nokatakana 30aa\nokatakanahalfwidth ff75\nokorean 3157\n" +
	"olehebrew 5ab\nomacronacute 1e53\nomacrongrave 1e51\nomdeva 950\nomegacyrillic 461\nomegalatinclosed 277\n" +
	"omegaroundcyrillic 47b\nomegatitlocyrillic 47d\nomgujarati ad0\nomonospace ff4f\nonearabic 661\nonebengali 9e7\n" +
	"onecircle 2460\nonecircleinversesansserif 278a\nonedeva 967\nonedotenleader 2024\nonegujarati ae7\n" +
	"onegurmukhi a67\nonehackarabic 661\nonehangzhou 3021\noneideographicparen 3220\noneinferior 2081\n" +
	"onemonospace ff11\nonenumeratorbengali 9f4\noneparen 2474\noneperiod 2488\nonepersian 6f1\noneroman 2170\n" +
	"onethai e51\noogonek 1eb\noogonekmacron 1ed\noogurmukhi a13\noomatragurmukhi a4b\noopen 254\noparen 24aa\n" +
	"option 2325\noshortdeva 912\noshortvowelsigndeva 94a\nosmallhiragana 3049\nosmallkatakana 30a9\n" +
	"osmallkatakanahalfwidth ff6b\nostrokeacute 1ff\notcyrillic 47f\notildeacute 1e4d\notildedieresis 1e4f\n" +
	"oubopomofo 3121\noverline 203e\noverlinecenterline fe4a\noverlinecmb 305\noverlinedashed fe49\n" +
	"overlinedblwavy fe4c\noverlinewavy fe4b\noverscore af\novowelsignbengali 9cb\novowelsigndeva 94b\n" +
	"ovowelsigngujarati acb\npaampssquare 3380\npaasentosquare 332b\npabengali 9aa\npacute 1e55\npadeva 92a\n" +
	"pagedown 21df\npageup 21de\npagujarati aaa\npagurmukhi a2a\npahiragana 3071\npaiyannoithai e2f\n" +
	"pakatakana 30d1\npalatalizationcyrilliccmb 484\npalochkacyrillic 4c0\npansioskorean 317f\nparallel 2225\n" +
	"parenleftaltonearabic fd3e\nparenleftinferior 208d\nparenleftmonospace ff08\nparenleftsmall fe59\n" +
	"parenleftsuperior 207d\nparenleftvertical fe35\nparenrightaltonearabic fd3f\nparenrightinferior 208e\n" +
	"parenrightmonospace ff09\nparenrightsmall fe5a\nparenrightsuperior 207e\nparenrightvertical fe36\n" +
	"paseqhebrew 5c0\npashtahebrew 599\npasquare 33a9\npatah 5b7\npatah11 5b7\npatah1d 5b7\npatah2a 5b7\n" +
	"patahhebrew 5b7\npatahnarrowhebrew 5b7\npatahquarterhebrew 5b7\npatahwidehebrew 5b7\npazerhebrew 5a1\n" +
	"pbopomofo 3106\npcircle 24df\npdotaccent 1e57\npe 5e4\npecyrillic 43f\npedagesh fb44\npedageshhebrew fb44\n" +
	"peezisquare 333b\npefinaldageshhebrew fb43\npeharabic 67e\npeharmenian 57a\npehebrew 5e4\npehfinalarabic fb57\n" +
	"pehinitialarabic fb58\npehiragana 307a\npehmedialarabic fb59\npekatakana 30da\npemiddlehookcyrillic 4a7\n" +
	"perafehebrew fb4e\npercentarabic 66a\npercentmonospace ff05\npercentsmall fe6a\nperiodarmenian 589\n" +
	"periodhalfwidth ff61\nperiodmonospace ff0e\nperiodsmall fe52\nperispomenigreekcmb 342\npfsquare 338a\n" +
	"phabengali 9ab\nphadeva 92b\nphagujarati aab\nphagurmukhi a2b\nphieuphacirclekorean 327a\n" +
	"phieuphaparenkorean 321a\nphieuphcirclekorean 326c\nphieuphkorean 314d\nphieuphparenkorean 320c\nphilatin 278\n" +
	"phinthuthai e3a\nphisymbolgreek 3d5\nphook 1a5\nphophanthai e1e\nphophungthai e1c\nphosamphaothai e20\n" +
	"pieupacirclekorean 3273\npieupaparenkorean 3213\npieupcieuckorean 3176\npieupcirclekorean 3265\n" +
	"pieupkiyeokkorean 3172\npieupkorean 3142\npieupparenkorean 3205\npieupsioskiyeokkorean 3174\n" +
	"pieupsioskorean 3144\npieupsiostikeutkorean 3175\npieupthieuthkorean 3177\npieuptikeutkorean 3173\n" +
	"pihiragana 3074\npikatakana 30d4\npisymbolgreek 3d6\npiwrarmenian 583\nplusbelowcmb 31f\npluscircle 2295\n" +
	"plusmod 2d6\nplusmonospace ff0b\nplussmall fe62\nplussuperior 207a\npmonospace ff50\npmsquare 33d8\n" +
	"pohiragana 307d\npointingindexdownwhite 261f\npointingindexleftwhite 261c\npointingindexrightwhite 261e\n" +
	"pointingindexupwhite 261d\npokatakana 30dd\npoplathai e1b\npostalmark 3012\npostalmarkface 3020\npparen 24ab\n" +
	"precedes 227a\nprescription 211e\nprimemod 2b9\nprimereversed 2035\nprojective 2305\nprolongedkana 30fc\n" +
	"propellor 2318\nproportion 2237\npsicyrillic 471\npsilipneumatacyrilliccmb 486\npssquare 33b0\npuhiragana 3077\n" +
	"pukatakana 30d7\npvsquare 33b4\npwsquare 33ba\nqadeva 958\nqadmahebrew 5a8\nqafarabic 642\nqaffinalarabic fed6\n" +
	"qafinitialarabic fed7\nqafmedialarabic fed8\nqamats 5b8\nqamats10 5b8\nqamats1a 5b8\nqamats1c 5b8\n" +
	"qamats27 5b8\nqamats29 5b8\nqamats33 5b8\nqamatsde 5b8\nqamatshebrew 5b8\nqamatsnarrowhebrew 5b8\n" +
	"qamatsqatanhebrew 5b8\nqamatsqatannarrowhebrew 5b8\nqamatsqatanquarterhebrew 5b8\nqamatsqatanwidehebrew 5b8\n" +
	"qamatsquarterhebrew 5b8\nqamatswidehebrew 5b8\nqarneyparahebrew 59f\nqbopomofo 3111\nqcircle 24e0\nqhook 2a0\n" +
	"qmonospace ff51\nqof 5e7\nqofdagesh fb47\nqofdageshhebrew fb47\nqofhebrew 5e7\nqparen 24ac\nquarternote 2669\n" +
	"qubuts 5bb\nqubuts18 5bb\nqubuts25 5bb\nqubuts31 5bb\nqubutshebrew 5bb\nqubutsnarrowhebrew 5bb\n" +
	"qubutsquarterhebrew 5bb\nqubutswidehebrew 5bb\nquestionarabic 61f\nquestionarmenian 55e\nquestiongreek 37e\n" +
	"questionmonospace ff1f\nquotedblmonospace ff02\nquotedblprime 301e\nquotedblprimereversed 301d\n" +
	"quoteleftreversed 201b\nquoterightn 149\nquotesinglemonospace ff07\nraarmenian 57c\nrabengali 9b0\nradeva 930\n" +
	"radoverssquare 33ae\nradoverssquaredsquare 33af\nradsquare 33ad\nrafe 5bf\nrafehebrew 5bf\nragujarati ab0\n" +
	"ragurmukhi a30\nrahiragana 3089\nrakatakana 30e9\nrakatakanahalfwidth ff97\nralowerdiagonalbengali 9f1\n" +
	"ramiddlediagonalbengali 9f0\nramshorn 264\nratio 2236\nrbopomofo 3116\nrcedilla 157\nrcircle 24e1\n" +
	"rdblgrave 211\nrdotaccent 1e59\nrdotbelow 1e5b\nrdotbelowmacron 1e5d\nreferencemark 203b\nreharabic 631\n" +
	"reharmenian 580\nrehfinalarabic feae\nrehiragana 308c\nrekatakana 30ec\nrekatakanahalfwidth ff9a\nresh 5e8\n" +
	"reshdageshhebrew fb48\nreshhebrew 5e8\nreversedtilde 223d\nreviahebrew 597\nreviamugrashhebrew 597\n" +
	"rfishhook 27e\nrfishhookreversed 27f\nrhabengali 9dd\nrhadeva 95d\nrhook 27d\nrhookturned 27b\n" +
	"rhookturnedsuperior 2b5\nrhosymbolgreek 3f1\nrhotichookmod 2de\nrieulacirclekorean 3271\n" +
	"rieulaparenkorean 3211\nrieulcirclekorean 3263\nrieulhieuhkorean 3140\nrieulkiyeokkorean 313a\n" +
	"rieulkiyeoksioskorean 3169\nrieulkorean 3139\nrieulmieumkorean 313b\nrieulpansioskorean 316c\n" +
	"rieulparenkorean 3203\nrieulphieuphkorean 313f\nrieulpieupkorean 313c\nrieulpieupsioskorean 316b\n" +
	"rieulsioskorean 313d\nrieulthieuthkorean 313e\nrieultikeutkorean 316a\nrieulyeorinhieuhkorean 316d\n" +
	"rightangle 221f\nrighttackbelowcmb 319\nrighttriangle 22bf\nrihiragana 308a\nrikatakana 30ea\n" +
	"rikatakanahalfwidth ff98\nringbelowcmb 325\nringcmb 30a\nringhalfleft 2bf\nringhalfleftarmenian 559\n" +
	"ringhalfleftbelowcmb 31c\nringhalfleftcentered 2d3\nringhalfright 2be\nringhalfrightbelowcmb 339\n" +
	"ringhalfrightcentered 2d2\nrinvertedbreve 213\nrittorusquare 3351\nrlinebelow 1e5f\nrlongleg 27c\n" +
	"rlonglegturned 27a\nrmonospace ff52\nrohiragana 308d\nrokatakana 30ed\nrokatakanahalfwidth ff9b\nroruathai e23\n" +
	"rparen 24ad\nrrabengali 9dc\nrradeva 931\nrragurmukhi a5c\nrreharabic 691\nrrehfinalarabic fb8d\n" +
	"rrvocalicbengali 9e0\nrrvocalicdeva 960\nrrvocalicgujarati ae0\nrrvocalicvowelsignbengali 9c4\n" +
	"rrvocalicvowelsigndeva 944\nrrvocalicvowelsigngujarati ac4\nrturned 279\nrturnedsuperior 2b4\nruhiragana 308b\n" +
	"rukatakana 30eb\nrukatakanahalfwidth ff99\nrupeemarkbengali 9f2\nrupeesignbengali 9f3\nruthai e24\n" +
	"rvocalicbengali 98b\nrvocalicdeva 90b\nrvocalicgujarati a8b\nrvocalicvowelsignbengali 9c3\n" +
	"rvocalicvowelsigndeva 943\nrvocalicvowelsigngujarati ac3\nsabengali 9b8\nsacutedotaccent 1e65\nsadarabic 635\n" +
	"sadeva 938\nsadfinalarabic feba\nsadinitialarabic febb\nsadmedialarabic febc\nsagujarati ab8\nsagurmukhi a38\n" +
	"sahiragana 3055\nsakatakana 30b5\nsakatakanahalfwidth ff7b\nsallallahoualayhewasallamarabic fdfa\nsamekh 5e1\n" +
	"samekhdagesh fb41\nsamekhdageshhebrew fb41\nsamekhhebrew 5e1\nsaraaathai e32\nsaraaethai e41\n" +
	"saraaimaimalaithai e44\nsaraaimaimuanthai e43\nsaraamthai e33\nsaraathai e30\nsaraethai e40\nsaraiithai e35\n" +
	"saraithai e34\nsaraothai e42\nsaraueethai e37\nsarauethai e36\nsarauthai e38\nsarauuthai e39\nsbopomofo 3119\n" +
	"scarondotaccent 1e67\nschwa 259\nschwacyrillic 4d9\nschwadieresiscyrillic 4db\nschwahook 25a\nscircle 24e2\n" +
	"sdotaccent 1e61\nsdotbelow 1e63\nsdotbelowdotaccent 1e69\nseagullbelowcmb 33c\nsecondtonechinese 2ca\n" +
	"seenarabic 633\nseenfinalarabic feb2\nseeninitialarabic feb3\nseenmedialarabic feb4\nsegol 5b6\nsegol13 5b6\n" +
	"segol1f 5b6\nsegol2c 5b6\nsegolhebrew 5b6\nsegolnarrowhebrew 5b6\nsegolquarterhebrew 5b6\nsegoltahebrew 592\n" +
	"segolwidehebrew 5b6\nseharmenian 57d\nsehiragana 305b\nsekatakana 30bb\nsekatakanahalfwidth ff7e\n" +
	"semicolonarabic 61b\nsemicolonmonospace ff1b\nsemicolonsmall fe54\nsemivoicedmarkkana 309c\n" +
	"semivoicedmarkkanahalfwidth ff9f\nsentisquare 3322\nsentosquare 3323\nsevenarabic 667\nsevenbengali 9ed\n" +
	"sevencircle 2466\nsevencircleinversesansserif 2790\nsevendeva 96d\nsevengujarati aed\nsevengurmukhi a6d\n" +
	"sevenhackarabic 667\nsevenhangzhou 3027\nsevenideographicparen 3226\nseveninferior 2087\nsevenmonospace ff17\n" +
	"sevenparen 247a\nsevenperiod 248e\nsevenpersian 6f7\nsevenroman 2176\nsevensuperior 2077\nseventeencircle 2470\n" +
	"seventeenparen 2484\nseventeenperiod 2498\nseventhai e57\nsfthyphen ad\nshaarmenian 577\nshabengali 9b6\n" +
	"shacyrillic 448\nshaddaarabic 651\nshaddadammaarabic fc61\nshaddadammatanarabic fc5e\nshaddafathaarabic fc60\n" +
	"shaddakasraarabic fc62\nshaddakasratanarabic fc5f\nshadedark 2593\nshadelight 2591\nshademedium 2592\n" +
	"shadeva 936\nshagujarati ab6\nshagurmukhi a36\nshalshelethebrew 593\nshbopomofo 3115\nshchacyrillic 449\n" +
	"sheenarabic 634\nsheenfinalarabic feb6\nsheeninitialarabic feb7\nsheenmedialarabic feb8\nsheicoptic 3e3\n" +
	"sheqel 20aa\nsheqelhebrew 20aa\nsheva 5b0\nsheva115 5b0\nsheva15 5b0\nsheva22 5b0\nsheva2e 5b0\n" +
	"shevahebrew 5b0\nshevanarrowhebrew 5b0\nshevaquarterhebrew 5b0\nshevawidehebrew 5b0\nshhacyrillic 4bb\n" +
	"shimacoptic 3ed\nshin 5e9\nshindagesh fb49\nshindageshhebrew fb49\nshindageshshindot fb2c\n" +
	"shindageshshindothebrew fb2c\nshindageshsindot fb2d\nshindageshsindothebrew fb2d\nshindothebrew 5c1\n" +
	"shinhebrew 5e9\nshinshindot fb2a\nshinshindothebrew fb2a\nshinsindot fb2b\nshinsindothebrew fb2b\nshook 282\n" +
	"sigmafinal 3c2\nsigmalunatesymbolgreek 3f2\nsihiragana 3057\nsikatakana 30b7\nsikatakanahalfwidth ff7c\n" +
	"siluqhebrew 5bd\nsiluqlefthebrew 5bd\nsindothebrew 5c2\nsiosacirclekorean 3274\nsiosaparenkorean 3214\n" +
	"sioscieuckorean 317e\nsioscirclekorean 3266\nsioskiyeokkorean 317a\nsioskorean 3145\nsiosnieunkorean 317b\n" +
	"siosparenkorean 3206\nsiospieupkorean 317d\nsiostikeutkorean 317c\nsixarabic 666\nsixbengali 9ec\n" +
	"sixcircle 2465\nsixcircleinversesansserif 278f\nsixdeva 96c\nsixgujarati aec\nsixgurmukhi a6c\n" +
	"sixhackarabic 666\nsixhangzhou 3026\nsixideographicparen 3225\nsixinferior 2086\nsixmonospace ff16\n" +
	"sixparen 2479\nsixperiod 248d\nsixpersian 6f6\nsixroman 2175\nsixsuperior 2076\nsixteencircle 246f\n" +
	"sixteencurrencydenominatorbengali 9f9\nsixteenparen 2483\nsixteenperiod 2497\nsixthai e56\nslashmonospace ff0f\n" +
	"slong 17f\nslongdotaccent 1e9b\nsmonospace ff53\nsofpasuqhebrew 5c3\nsofthyphen ad\nsoftsigncyrillic 44c\n" +
	"sohiragana 305d\nsokatakana 30bd\nsokatakanahalfwidth ff7f\nsolidusshortoverlaycmb 337\nsorusithai e29\n" +
	"sosalathai e28\nsosothai e0b\nsosuathai e2a\nspacehackarabic 20\nspadesuitblack 2660\nspadesuitwhite 2664\n" +
	"sparen 24ae\nsquarebelowcmb 33b\nsquarecc 33c4\nsquarecm 339d\nsquarediagonalcrosshatchfill 25a9\n" +
	"squarehorizontalfill 25a4\nsquarekg 338f\nsquarekm 339e\nsquarekmcapital 33ce\nsquareln 33d1\nsquarelog 33d2\n" +
	"squaremg 338e\nsquaremil 33d5\nsquaremm 339c\nsquaremsquared 33a1\nsquareorthogonalcrosshatchfill 25a6\n" +
	"squareupperlefttolowerrightfill 25a7\nsquareupperrighttolowerleftfill 25a8\nsquareverticalfill 25a5\n" +
	"squarewhitewithsmallblack 25a3\nsrsquare 33db\nssabengali 9b7\nssadeva 937\nssagujarati ab7\n" +
	"ssangcieuckorean 3149\nssanghieuhkorean 3185\nssangieungkorean 3180\nssangkiyeokkorean 3132\n" +
	"ssangnieunkorean 3165\nssangpieupkorean 3143\nssangsioskorean 3146\nssangtikeutkorean 3138\n" +
	"sterlingmonospace ffe1\nstrokelongoverlaycmb 336\nstrokeshortoverlaycmb 335\nsubset 2282\nsubsetnotequal 228a\n" +
	"subsetorequal 2286\nsucceeds 227b\nsuhiragana 3059\nsukatakana 30b9\nsukatakanahalfwidth ff7d\nsukunarabic 652\n" +
	"superset 2283\nsupersetnotequal 228b\nsupersetorequal 2287\nsvsquare 33dc\nsyouwaerasquare 337c\ntabengali 9a4\n" +
	"tackdown 22a4\ntackleft 22a3\ntadeva 924\ntagujarati aa4\ntagurmukhi a24\ntaharabic 637\ntahfinalarabic fec2\n" +
	"tahinitialarabic fec3\ntahiragana 305f\ntahmedialarabic fec4\ntaisyouerasquare 337d\ntakatakana 30bf\n" +
	"takatakanahalfwidth ff80\ntatweelarabic 640\ntav 5ea\ntavdages fb4a\ntavdagesh fb4a\ntavdageshhebrew fb4a\n" +
	"tavhebrew 5ea\ntbopomofo 310a\ntccurl 2a8\ntcedilla 163\ntcheharabic 686\ntchehfinalarabic fb7b\n" +
	"tchehinitialarabic fb7c\ntchehmedialarabic fb7d\ntcircle 24e3\ntcircumflexbelow 1e71\ntdieresis 1e97\n" +
	"tdotaccent 1e6b\ntdotbelow 1e6d\ntecyrillic 442\ntedescendercyrillic 4ad\nteharabic 62a\ntehfinalarabic fe96\n" +
	"tehhahinitialarabic fca2\ntehhahisolatedarabic fc0c\ntehinitialarabic fe97\ntehiragana 3066\n" +
	"tehjeeminitialarabic fca1\ntehjeemisolatedarabic fc0b\ntehmarbutaarabic 629\ntehmarbutafinalarabic fe94\n" +
	"tehmedialarabic fe98\ntehmeeminitialarabic fca4\ntehmeemisolatedarabic fc0e\ntehnoonfinalarabic fc73\n" +
	"tekatakana 30c6\ntekatakanahalfwidth ff83\ntelephone 2121\ntelephoneblack 260e\ntelishagedolahebrew 5a0\n" +
	"telishaqetanahebrew 5a9\ntencircle 2469\ntenideographicparen 3229\ntenparen 247d\ntenperiod 2491\n" +
	"tenroman 2179\ntesh 2a7\ntet 5d8\ntetdagesh fb38\ntetdageshhebrew fb38\ntethebrew 5d8\ntetsecyrillic 4b5\n" +
	"tevirhebrew 59b\ntevirlefthebrew 59b\nthabengali 9a5\nthadeva 925\nthagujarati aa5\nthagurmukhi a25\n" +
	"thalarabic 630\nthalfinalarabic feac\nthanthakhatthai e4c\ntheharabic 62b\nthehfinalarabic fe9a\n" +
	"thehinitialarabic fe9b\nthehmedialarabic fe9c\nthereexists 2203\nthetasymbolgreek 3d1\n" +
	"thieuthacirclekorean 3279\nthieuthaparenkorean 3219\nthieuthcirclekorean 326b\nthieuthkorean 314c\n" +
	"thieuthparenkorean 320b\nthirteencircle 246c\nthirteenparen 2480\nthirteenperiod 2494\nthonangmonthothai e11\n" +
	"thook 1ad\nthophuthaothai e12\nthothahanthai e17\nthothanthai e10\nthothongthai e18\nthothungthai e16\n" +
	"thousandcyrillic 482\nthousandsseparatorarabic 66c\nthousandsseparatorpersian 66c\nthreearabic 663\n" +
	"threebengali 9e9\nthreecircle 2462\nthreecircleinversesansserif 278c\nthreedeva 969\nthreegujarati ae9\n" +
	"threegurmukhi a69\nthreehackarabic 663\nthreehangzhou 3023\nthreeideographicparen 3222\nthreeinferior 2083\n" +
	"threemonospace ff13\nthreenumeratorbengali 9f6\nthreeparen 2476\nthreeperiod 248a\nthreepersian 6f3\n" +
	"threeroman 2172\nthreethai e53\nthzsquare 3394\ntihiragana 3061\ntikatakana 30c1\ntikatakanahalfwidth ff81\n" +
	"tikeutacirclekorean 3270\ntikeutaparenkorean 3210\ntikeutcirclekorean 3262\ntikeutkorean 3137\n" +
	"tikeutparenkorean 3202\ntildebelowcmb 330\ntildecmb 303\ntildedoublecmb 360\ntildeoperator 223c\n" +
	"tildeoverlaycmb 334\ntildeverticalcmb 33e\ntimescircle 2297\ntipehahebrew 596\ntipehalefthebrew 596\n" +
	"tippigurmukhi a70\ntitlocyrilliccmb 483\ntiwnarmenian 57f\ntlinebelow 1e6f\ntmonospace ff54\ntoarmenian 569\n" +
	"tohiragana 3068\ntokatakana 30c8\ntokatakanahalfwidth ff84\ntonebarextrahighmod 2e5\ntonebarextralowmod 2e9\n" +
	"tonebarhighmod 2e6\ntonebarlowmod 2e8\ntonebarmidmod 2e7\ntonefive 1bd\ntonesix 185\ntonetwo 1a8\n" +
	"tonsquare 3327\ntopatakthai e0f\ntortoiseshellbracketleft 3014\ntortoiseshellbracketleftsmall fe5d\n" +
	"tortoiseshellbracketleftvertical fe39\ntortoiseshellbracketright 3015\ntortoiseshellbracketrightsmall fe5e\n" +
	"tortoiseshellbracketrightvertical fe3a\ntotaothai e15\ntpalatalhook 1ab\ntparen 24af\ntretroflexhook 288\n" +
	"ts 2a6\ntsadi 5e6\ntsadidagesh fb46\ntsadidageshhebrew fb46\ntsadihebrew 5e6\ntsecyrillic 446\ntsere 5b5\n" +
	"tsere12 5b5\ntsere1e 5b5\ntsere2b 5b5\ntserehebrew 5b5\ntserenarrowhebrew 5b5\ntserequarterhebrew 5b5\n" +
	"tserewidehebrew 5b5\ntshecyrillic 45b\nttabengali 99f\nttadeva 91f\nttagujarati a9f\nttagurmukhi a1f\n" +
	"tteharabic 679\nttehfinalarabic fb67\nttehinitialarabic fb68\nttehmedialarabic fb69\ntthabengali 9a0\n" +
	"tthadeva 920\ntthagujarati aa0\ntthagurmukhi a20\ntturned 287\ntuhiragana 3064\ntukatakana 30c4\n" +
	"tukatakanahalfwidth ff82\ntusmallhiragana 3063\ntusmallkatakana 30c3\ntusmallkatakanahalfwidth ff6f\n" +
	"twelvecircle 246b\ntwelveparen 247f\ntwelveperiod 2493\ntwelveroman 217b\ntwentycircle 2473\n" +
	"twentyhangzhou 5344\ntwentyparen 2487\ntwentyperiod 249b\ntwoarabic 662\ntwobengali 9e8\ntwocircle 2461\n" +
	"twocircleinversesansserif 278b\ntwodeva 968\ntwodotenleader 2025\ntwodotleader 2025\ntwodotleadervertical fe30\n" +
	"twogujarati ae8\ntwogurmukhi a68\ntwohackarabic 662\ntwohangzhou 3022\ntwoideographicparen 3221\n" +
	"twoinferior 2082\ntwomonospace ff12\ntwonumeratorbengali 9f5\ntwoparen 2475\ntwoperiod 2489\ntwopersian 6f2\n" +
	"tworoman 2171\ntwostroke 1bb\ntwothai e52\nubar 289\nubengali 989\nubopomofo 3128\nucaron 1d4\nucircle 24e4\n" +
	"ucircumflexbelow 1e77\nucyrillic 443\nudattadeva 951\nudblacute 171\nudblgrave 215\nudeva 909\n" +
	"udieresisacute 1d8\nudieresisbelow 1e73\nudieresiscaron 1da\nudieresiscyrillic 4f1\nudieresisgrave 1dc\n" +
	"udieresismacron 1d6\nugujarati a89\nugurmukhi a09\nuhiragana 3046\nuhungarumlautcyrillic 4f3\n" +
	"uinvertedbreve 217\nukatakana 30a6\nukatakanahalfwidth ff73\nukcyrillic 479\nukorean 315c\numacroncyrillic 4ef\n" +
	"umacrondieresis 1e7b\numatragurmukhi a41\numonospace ff55\nunderscoremonospace ff3f\nunderscorevertical fe33\n" +
	"underscorewavy fe4f\nunion 222a\nuniversal 2200\nuparen 24b0\nupperdothebrew 5c4\nupsilonlatin 28a\n" +
	"uptackbelowcmb 31d\nuptackmod 2d4\nuragurmukhi a73\nushortcyrillic 45e\nusmallhiragana 3045\n" +
	"usmallkatakana 30a5\nusmallkatakanahalfwidth ff69\nustraightcyrillic 4af\nustraightstrokecyrillic 4b1\n" +
	"utildeacute 1e79\nutildebelow 1e75\nuubengali 98a\nuudeva 90a\nuugujarati a8a\nuugurmukhi a0a\n" +
	"uumatragurmukhi a42\nuuvowelsignbengali 9c2\nuuvowelsigndeva 942\nuuvowelsigngujarati ac2\n" +
	"uvowelsignbengali 9c1\nuvowelsigndeva 941\nuvowelsigngujarati ac1\nvadeva 935\nvagujarati ab5\nvagurmukhi a35\n" +
	"vakatakana 30f7\nvav 5d5\nvavdagesh fb35\nvavdagesh65 fb35\nvavdageshhebrew fb35\nvavhebrew 5d5\nvavholam fb4b\n" +
	"vavholamhebrew fb4b\nvavvavhebrew 5f0\nvavyodhebrew 5f1\nvcircle 24e5\nvdotbelow 1e7f\nvecyrillic 432\n" +
	"veharabic 6a4\nvehfinalarabic fb6b\nvehinitialarabic fb6c\nvehmedialarabic fb6d\nvekatakana 30f9\nvenus 2640\n" +
	"verticalbar 7c\nverticallineabovecmb 30d\nverticallinebelowcmb 329\nverticallinelowmod 2cc\n" +
	"verticallinemod 2c8\nvewarmenian 57e\nvhook 28b\nvikatakana 30f8\nviramabengali 9cd\nviramadeva 94d\n" +
	"viramagujarati acd\nvisargabengali 983\nvisargadeva 903\nvisargagujarati a83\nvmonospace ff56\nvoarmenian 578\n" +
	"voicediterationhiragana 309e\nvoicediterationkatakana 30fe\nvoicedmarkkana 309b\nvoicedmarkkanahalfwidth ff9e\n" +
	"vokatakana 30fa\nvparen 24b1\nvtilde 1e7d\nvturned 28c\nvuhiragana 3094\nvukatakana 30f4\nwaekorean 3159\n" +
	"wahiragana 308f\nwakatakana 30ef\nwakatakanahalfwidth ff9c\nwakorean 3158\nwasmallhiragana 308e\n" +
	"wasmallkatakana 30ee\nwattosquare 3357\nwavedash 301c\nwavyunderscorevertical fe34\nwawarabic 648\n" +
	"wawfinalarabic feee\nwawhamzaabovearabic 624\nwawhamzaabovefinalarabic fe86\nwbsquare 33dd\nwcircle 24e6\n" +
	"wdotaccent 1e87\nwdotbelow 1e89\nwehiragana 3091\nwekatakana 30f1\nwekorean 315e\nweokorean 315d\n" +
	"whitebullet 25e6\nwhitecircle 25cb\nwhitecircleinverse 25d9\nwhitecornerbracketleft 300e\n" +
	"whitecornerbracketleftvertical fe43\nwhitecornerbracketright 300f\nwhitecornerbracketrightvertical fe44\n" +
	"whitediamond 25c7\nwhitediamondcontainingblacksmalldiamond 25c8\nwhitedownpointingsmalltriangle 25bf\n" +
	"whitedownpointingtriangle 25bd\nwhiteleftpointingsmalltriangle 25c3\nwhiteleftpointingtriangle 25c1\n" +
	"whitelenticularbracketleft 3016\nwhitelenticularbracketright 3017\nwhiterightpointingsmalltriangle 25b9\n" +
	"whiterightpointingtriangle 25b7\nwhitesmallsquare 25ab\nwhitesmilingface 263a\nwhitesquare 25a1\n" +
	"whitestar 2606\nwhitetelephone 260f\nwhitetortoiseshellbracketleft 3018\nwhitetortoiseshellbracketright 3019\n" +
	"whiteuppointingsmalltriangle 25b5\nwhiteuppointingtriangle 25b3\nwihiragana 3090\nwikatakana 30f0\n" +
	"wikorean 315f\nwmonospace ff57\nwohiragana 3092\nwokatakana 30f2\nwokatakanahalfwidth ff66\nwon 20a9\n" +
	"wonmonospace ffe6\nwowaenthai e27\nwparen 24b2\nwring 1e98\nwsuperior 2b7\nwturned 28d\nwynn 1bf\n" +
	"xabovecmb 33d\nxbopomofo 3112\nxcircle 24e7\nxdieresis 1e8d\nxdotaccent 1e8b\nxeharmenian 56d\nxmonospace ff58\n" +
	"xparen 24b3\nxsuperior 2e3\nyaadosquare 334e\nyabengali 9af\nyadeva 92f\nyaekorean 3152\nyagujarati aaf\n" +
	"yagurmukhi a2f\nyahiragana 3084\nyakatakana 30e4\nyakatakanahalfwidth ff94\nyakorean 3151\nyamakkanthai e4e\n" +
	"yasmallhiragana 3083\nyasmallkatakana 30e3\nyasmallkatakanahalfwidth ff6c\nyatcyrillic 463\nycircle 24e8\n" +
	"ydotaccent 1e8f\nyeharabic 64a\nyehbarreearabic 6d2\nyehbarreefinalarabic fbaf\nyehfinalarabic fef2\n" +
	"yehhamzaabovearabic 626\nyehhamzaabovefinalarabic fe8a\nyehhamzaaboveinitialarabic fe8b\n" +
	"yehhamzaabovemedialarabic fe8c\nyehinitialarabic fef3\nyehmedialarabic fef4\nyehmeeminitialarabic fcdd\n" +
	"yehmeemisolatedarabic fc58\nyehnoonfinalarabic fc94\nyehthreedotsbelowarabic 6d1\nyekorean 3156\n" +
	"yenmonospace ffe5\nyeokorean 3155\nyeorinhieuhkorean 3186\nyerahbenyomohebrew 5aa\nyerahbenyomolefthebrew 5aa\n" +
	"yericyrillic 44b\nyerudieresiscyrillic 4f9\nyesieungkorean 3181\nyesieungpansioskorean 3183\n" +
	"yesieungsioskorean 3182\nyetivhebrew 59a\nyhook 1b4\nyiarmenian 575\nyicyrillic 457\nyikorean 3162\n" +
	"yinyang 262f\nyiwnarmenian 582\nymonospace ff59\nyod 5d9\nyoddagesh fb39\nyoddageshhebrew fb39\nyodhebrew 5d9\n" +
	"yodyodhebrew 5f2\nyodyodpatahhebrew fb1f\nyohiragana 3088\nyoikorean 3189\nyokatakana 30e8\n" +
	"yokatakanahalfwidth ff96\nyokorean 315b\nyosmallhiragana 3087\nyosmallkatakana 30e7\n" +
	"yosmallkatakanahalfwidth ff6e\nyotgreek 3f3\nyoyaekorean 3188\nyoyakorean 3187\nyoyakthai e22\nyoyingthai e0d\n" +
	"yparen 24b4\nypogegrammeni 37a\nypogegrammenigreekcmb 345\nyr 1a6\nyring 1e99\nysuperior 2b8\nyturned 28e\n" +
	"yuhiragana 3086\nyuikorean 318c\nyukatakana 30e6\nyukatakanahalfwidth ff95\nyukorean 3160\nyusbigcyrillic 46b\n" +
	"yusbigiotifiedcyrillic 46d\nyuslittlecyrillic 467\nyuslittleiotifiedcyrillic 469\nyusmallhiragana 3085\n" +
	"yusmallkatakana 30e5\nyusmallkatakanahalfwidth ff6d\nyuyekorean 318b\nyuyeokorean 318a\nyyabengali 9df\n" +
	"yyadeva 95f\nzaarmenian 566\nzadeva 95b\nzagurmukhi a5b\nzaharabic 638\nzahfinalarabic fec6\n" +
	"zahinitialarabic fec7\nzahiragana 3056\nzahmedialarabic fec8\nzainarabic 632\nzainfinalarabic feb0\n" +
	"zakatakana 30b6\nzaqefgadolhebrew 595\nzaqefqatanhebrew 594\nzarqahebrew 598\nzayin 5d6\nzayindagesh fb36\n" +
	"zayindageshhebrew fb36\nzayinhebrew 5d6\nzbopomofo 3117\nzcircle 24e9\nzcircumflex 1e91\nzcurl 291\nzdot 17c\n" +
	"zdotbelow 1e93\nzecyrillic 437\nzedescendercyrillic 499\nzedieresiscyrillic 4df\nzehiragana 305c\n" +
	"zekatakana 30bc\nzeroarabic 660\nzerobengali 9e6\nzerodeva 966\nzerogujarati ae6\nzerogurmukhi a66\n" +
	"zerohackarabic 660\nzeroinferior 2080\nzeromonospace ff10\nzeropersian 6f0\nzerosuperior 2070\nzerothai e50\n" +
	"zerowidthjoiner feff\nzerowidthnonjoiner 200c\nzerowidthspace 200b\nzhbopomofo 3113\nzhearmenian 56a\n" +
	"zhebrevecyrillic 4c2\nzhecyrillic 436\nzhedescendercyrillic 497\nzhedieresiscyrillic 4dd\nzihiragana 3058\n" +
	"zikatakana 30b8\nzinorhebrew 5ae\nzlinebelow 1e95\nzmonospace ff5a\nzohiragana 305e\nzokatakana 30be\n" +
	"zparen 24b5\nzretroflexhook 290\nzstroke 1b6\nzuhiragana 305a\nzukatakana 30ba\n"

// runaAGL busca un nombre en nombresAGL, partiendo la lista por la mitad: así no hay que montar ninguna tabla. 0 si no está.
func runaAGL(n string) rune {
	linea := func(i int) (ini int) { return strings.LastIndexByte(nombresAGL[:i], '\n') + 1 }
	clave := func(ini int) string { return nombresAGL[ini : ini+strings.IndexByte(nombresAGL[ini:], ' ')] }
	// La primera posición cuya línea va detrás de n: la anterior es la suya, si está.
	i := sort.Search(len(nombresAGL), func(i int) bool { return clave(linea(i)) > n })
	if i == 0 {
		return 0
	}
	ini := linea(i - 1)
	if clave(ini) != n {
		return 0
	}
	h := nombresAGL[ini+len(n)+1:]
	v, _ := strconv.ParseUint(h[:strings.IndexByte(h, '\n')], 16, 32)
	return rune(v)
}
