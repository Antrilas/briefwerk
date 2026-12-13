#!/usr/bin/env python3
"""Prüft, ob ein von Briefwerk erzeugtes PDF zum Ausgabe-Modus passt.

Aufruf: check-pdf.py flat|source datei.pdf

flat   – PDF/A-2, keine eingebetteten Dateien, kein Autor in den Metadaten
source – PDF/A-3, eingebettete Quelldaten (briefwerk-quelle.json)

Komprimierte Streams werden entpackt, damit auch Einträge in
Objekt-Streams gefunden werden.
"""
import re
import sys
import zlib


def expand(raw: bytes) -> bytes:
    out = [raw]
    for m in re.finditer(rb"stream\r?\n(.*?)\r?\nendstream", raw, re.S):
        try:
            out.append(zlib.decompress(m.group(1)))
        except zlib.error:
            pass
    return b"\n".join(out)


def main() -> int:
    mode, path = sys.argv[1], sys.argv[2]
    data = expand(open(path, "rb").read())
    part = re.search(rb"<pdfaid:part>(\d)</pdfaid:part>", data)
    creator = re.search(rb"<dc:creator>(.*?)</dc:creator>", data, re.S)
    facts = {
        "pdfa_part": part.group(1).decode() if part else None,
        "embedded_files": b"/EmbeddedFile" in data,
        "source_json": b"briefwerk-quelle.json" in data,
        "author": bool(creator and re.search(rb"<rdf:li[^>]*>[^<]+</rdf:li>", creator.group(1))),
    }
    if mode == "flat":
        expected = {"pdfa_part": "2", "embedded_files": False, "source_json": False, "author": False}
    elif mode == "source":
        expected = {"pdfa_part": "3", "embedded_files": True, "source_json": True, "author": True}
    else:
        print(f"unbekannter Modus {mode}", file=sys.stderr)
        return 2
    failed = {k: (facts[k], v) for k, v in expected.items() if facts[k] != v}
    for k, v in facts.items():
        mark = "FEHLER" if k in failed else "ok"
        print(f"  {mark:6} {k} = {v}" + (f" (erwartet {expected[k]})" if k in failed else ""))
    return 1 if failed else 0


if __name__ == "__main__":
    sys.exit(main())
