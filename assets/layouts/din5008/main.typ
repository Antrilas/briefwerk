// Einstiegspunkt: Briefwerk schreibt die Briefdaten nach /letter.json
// (relativ zur Projektwurzel des Render-Arbeitsverzeichnisses).
#import "lib.typ": letter

#letter(json("/letter.json"))
