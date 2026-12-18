// Briefwerk – DIN-5008-Briefbogen (Form A und B)
//
// Alle Maße nach DIN 5008:2020 / DIN 676. Positionen werden absolut auf
// dem Blatt gesetzt, damit Anschriftfeld, Infoblock und Marken unabhängig
// vom Inhalt exakt sitzen.

#import "@preview/cmarker:0.1.10"

// Zeilenraster: 1/6 Zoll = 12 pt = 4,23 mm (DIN-Schreibzeile)
#let line-height = 12pt

// Geometrie je Form. Alle Werte vom oberen bzw. linken Blattrand.
#let geometry = (
  A: (
    header-height: 27mm,
    address-top: 27mm,
    info-top: 32mm,
    ref-line: 80.46mm,
    fold-marks: (87mm, 192mm),
  ),
  B: (
    header-height: 45mm,
    address-top: 45mm,
    info-top: 50mm,
    ref-line: 98.46mm,
    fold-marks: (105mm, 210mm),
  ),
)

#let page-left = 25mm
#let page-right = 20mm
#let address-left = 20mm
#let address-width = 85mm
#let address-inset = 5mm
#let note-zone-height = 17.7mm
#let address-zone-height = 27.3mm
#let info-left = 125mm
#let info-width = 75mm
#let punch-mark = 148.5mm
#let follow-top = 20mm
#let footer-bottom = 10mm

// Unsichtbare Messpunkte für automatische Layout-Tests (`typst query`).
#let probe(name) = context {
  let p = here().position()
  [#metadata((name: name, page: p.page, x: p.x, y: p.y))<bw-probe>]
}

#let small(body) = text(size: 8pt, top-edge: 0.8 * 9pt, bottom-edge: -0.2 * 9pt, body)

#let markdown(src) = cmarker.render(
  src,
  raw-typst: false,
  set-document-title: false,
  // Anführungszeichen setzt Typst sprachabhängig („…“), siehe show-Regeln in letter()
  smart-punctuation: false,
  html: (
    pagebreak: ("void", attrs => pagebreak(weak: true)),
  ),
)

#let lines-of(arr) = {
  let arr = arr.filter(l => l != none and l.trim() != "")
  arr.join(linebreak())
}

// ---------------------------------------------------------------------------
// Bausteine der ersten Seite
// ---------------------------------------------------------------------------

#let header-block(sender, geo) = {
  place(top + left, dx: 0mm, dy: 0mm, probe("header"))
  // Briefkopf: Logo links, Name rechts; beides innerhalb der Kopfhöhe der Form
  let y0 = if geo.header-height < 40mm { 8mm } else { 12mm }
  let height = geo.header-height - y0 - 4mm
  if sender.at("logo", default: "") not in (none, "") {
    place(top + left, dx: page-left, dy: y0, box(
      width: 80mm,
      height: height,
      align(left + horizon, image(sender.logo, height: calc.min(18mm, height.to-absolute()), fit: "contain")),
    ))
  }
  place(
    top + right,
    dx: -page-right,
    dy: y0,
    box(width: 100mm, height: height, align(right + horizon, {
      text(size: 15pt, weight: "semibold", tracking: 0.3pt, sender.name)
      if sender.at("tagline", default: none) not in (none, "") {
        linebreak()
        small(sender.tagline)
      }
    })),
  )
}

// Internetmarke mit Anschrift: ersetzt Rücksendeangabe und Anschrift. Das
// Bild der Post wird nie skaliert (Breite = Originalbreite bei 300 dpi).
#let postage-left = 22.5mm
#let postage-top = 5mm
// Größe der PNG laut Testkauf (DPI300, ADDRESS_ZONE): 1004 × 508 px = 85 × 43 mm
#let postage-placeholder = (width: 85mm, height: 43mm)

#let postage-block(p, geo) = {
  place(top + left, dx: postage-left, dy: geo.address-top + postage-top, {
    probe("postage")
    if p.at("image", default: none) != none {
      image(p.image, width: p.at("width-mm") * 1mm)
    } else {
      box(
        width: postage-placeholder.width,
        height: postage-placeholder.height,
        stroke: (paint: luma(150), thickness: 0.6pt, dash: "dashed"),
        inset: 3mm,
        align(center + horizon, text(size: 9pt, fill: luma(110))[
          *Internetmarke mit Anschrift*\
          wird beim Erstellen gekauft und hier\
          in Originalgröße eingesetzt
        ]),
      )
    }
  })
}

#let address-block(data, geo) = {
  let p = data.at("postage", default: none)
  if p != none { return postage-block(p, geo) }
  let r = data.recipient
  let ret = data.sender.at("return-line", default: none)
  let notes = r.at("notes", default: ())
  place(top + left, dx: address-left, dy: geo.address-top, {
    probe("address-field")
    // Zusatz- und Vermerkzone (5 Zeilen)
    box(width: address-width, height: note-zone-height, inset: (x: address-inset), {
      if ret not in (none, "") {
        place(top + left, dy: 1.5mm, small(underline(offset: 1.5pt, stroke: 0.4pt, ret)))
      }
      if notes.len() > 0 {
        place(bottom + left, dy: -1mm, text(size: 9pt, top-edge: 0.8 * 10pt, bottom-edge: -0.2 * 10pt, lines-of(notes)))
      }
    })
  })
  // Anschriftzone (6 Zeilen)
  place(top + left, dx: address-left, dy: geo.address-top + note-zone-height, box(
    width: address-width,
    height: address-zone-height,
    inset: (x: address-inset, top: 0.6mm),
    {
      probe("address-zone")
      par(leading: 0pt, lines-of(r.lines))
    },
  ))
}

#let info-grid(data) = {
  let rows = data.at("info", default: ()).filter(i => i.at("value", default: "") != "")
  rows.push((label: "Datum", value: data.date))
  set text(size: 8pt, top-edge: 0.8 * 11pt, bottom-edge: -0.2 * 11pt)
  grid(
    columns: (27mm, 1fr),
    row-gutter: 0pt,
    column-gutter: 2mm,
    ..rows.map(i => (
      text(fill: luma(35%), i.label),
      text(size: 9pt, i.value),
    )).flatten(),
  )
}

#let info-block(data, geo) = place(top + left, dx: info-left, dy: geo.info-top, box(width: info-width, {
  probe("info-block")
  info-grid(data)
}))

// Bezugszeichenzeile (DIN 5008): Leitwörter klein, darunter die Angaben,
// Spalten an den Fluchtpunkten 25 / 75,8 / 126,6 / 177,4 mm; Datum ganz rechts.
#let ref-tab = 50.8mm
#let ref-line-block(data, geo) = {
  let items = data.at("info", default: ()).filter(i => i.at("value", default: "") != "")
  let cols = items.slice(0, calc.min(3, items.len()))
  place(top + left, dx: page-left, dy: geo.ref-line, {
    probe("ref-line")
    for (i, it) in cols.enumerate() + ((3, (label: "Datum", value: data.date)),) {
      place(top + left, dx: i * ref-tab, box(width: ref-tab - 2mm, {
        small(text(fill: luma(35%), it.label))
        linebreak()
        text(size: 10pt, it.value)
      }))
    }
  })
}

#let marks(geo) = {
  let stroke = 0.3pt + luma(45%)
  for y in geo.fold-marks {
    place(top + left, dx: 4mm, dy: y, line(length: 5mm, stroke: stroke))
  }
  place(top + left, dx: 4mm, dy: punch-mark, line(length: 8mm, stroke: stroke))
  place(top + left, dx: 4mm, dy: geo.fold-marks.at(0), probe("fold-mark-1"))
  place(top + left, dx: 4mm, dy: geo.fold-marks.at(1), probe("fold-mark-2"))
  place(top + left, dx: 4mm, dy: punch-mark, probe("punch-mark"))
}

#let footer-content(sender) = {
  let cols = sender.at("footer", default: ())
  if cols.len() == 0 { return }
  small(text(fill: luma(30%), grid(
    columns: (1fr,) * cols.len(),
    column-gutter: 4mm,
    ..cols.map(c => lines-of(c)),
  )))
}

// ---------------------------------------------------------------------------
// Brief
// ---------------------------------------------------------------------------

#let letter(data) = {
  let layout = data.at("layout", default: (:))
  let form = layout.at("form", default: "B")
  let geo = geometry.at(form)
  let show-marks = layout.at("marks", default: true)
  let ref-line = layout.at("ref-style", default: "block") == "line"
  let font-size = 11pt
  let out = data.at("output", default: (:))
  let flat = out.at("flat", default: true)
  // Adressblatt: nur Kopf, Anschrift, Infoblock, optional Betreff und Anlagen
  let sheet = data.at("kind", default: "") == "sheet"

  set document(
    title: if data.subject != "" { data.subject } else if sheet { "Adressblatt" } else { "" },
    author: if flat { () } else { data.sender.name },
    keywords: (),
  )
  set text(
    lang: "de",
    region: "DE",
    font: "Source Sans 3",
    size: font-size,
    top-edge: 0.8 * line-height,
    bottom-edge: -0.2 * line-height,
    hyphenate: false,
  )
  set par(leading: 0pt, spacing: line-height, justify: false)
  set list(spacing: 0pt, body-indent: 0.6em)
  set enum(spacing: 0pt, body-indent: 0.6em)
  set table(
    stroke: 0.4pt + luma(60%),
    inset: (x: 1.5mm, y: 0.8mm),
    fill: (_, y) => if y == 0 { luma(93%) },
  )
  show table.cell.where(y: 0): set text(weight: "semibold")
  show heading: it => block(above: line-height, below: 0pt, sticky: true,
    text(size: font-size, weight: "semibold", it.body))
  show strong: set text(weight: "semibold")
  // Typografie: gerade Anführungszeichen → „…“ bzw. ‚…‘, Apostroph → ’, -- → –
  show "\"": smartquote(double: true)
  show "'": smartquote(double: false)
  show regex("-{2,3}"): it => if it.text == "---" { "—" } else { "–" }

  // Platz unten für Seitenzahl + Geschäftsangaben
  let footer-cols = data.sender.at("footer", default: ())
  let footer-lines = calc.max(0, ..footer-cols.map(c => c.len()))
  let footer-height = footer-lines * 9pt
  let bottom-margin = footer-bottom + footer-height + 14mm

  if out.at("attach-source", default: false) {
    pdf.attach(
      "briefwerk-quelle.json",
      read("/source.json", encoding: none),
      relationship: "source",
      mime-type: "application/json",
      description: "Briefwerk-Quelldaten dieses Briefes",
    )
  }

  set page(
    paper: "a4",
    margin: (left: page-left, right: page-right, top: follow-top, bottom: bottom-margin),
    background: context {
      if counter(page).get().first() == 1 {
        header-block(data.sender, geo)
        address-block(data, geo)
        if ref-line { ref-line-block(data, geo) } else { info-block(data, geo) }
        if show-marks { marks(geo) }
      }
    },
    footer-descent: 0pt,
    footer: context {
      let total = counter(page).final().first()
      let current = counter(page).get().first()
      set align(bottom)
      block(width: 100%, {
        if total > 1 {
          align(right, small[Seite #current von #total])
          v(3mm)
        }
        if current == 1 or layout.at("footer-every-page", default: false) {
          footer-content(data.sender)
        }
        v(footer-bottom)
      })
    },
  )

  // Beginn des Brieftextes: zwei Leerzeilen unter Anschriftfeld bzw. Infoblock
  context {
    let address-end = geo.address-top + note-zone-height + address-zone-height
    let postage = data.at("postage", default: none)
    if postage != none {
      // eine hohe Marke (lange Anschrift) darf nicht in den Betreff ragen
      let h = postage.at("height-mm", default: none)
      let h = if h == none { postage-placeholder.height } else { h * 1mm }
      address-end = calc.max(address-end.to-absolute(), (geo.address-top + postage-top + h).to-absolute())
    }
    let info-end = if ref-line {
      geo.ref-line + 2 * line-height
    } else {
      geo.info-top + measure(box(width: info-width, info-grid(data))).height
    }
    let start = calc.max(address-end.to-absolute(), info-end.to-absolute()) + 2 * line-height
    v(start - follow-top)
  }

  // Betreff
  probe("subject")
  if not sheet or data.subject != "" {
    block(below: 2 * line-height, text(weight: "semibold", data.subject))
  }

  if not sheet {

  // Anrede
  if data.at("salutation", default: "") != "" {
    block(below: line-height, data.salutation)
  }

  // Brieftext (Markdown)
  markdown(data.body)

  // Gruß und Unterschrift
  let sig = data.at("signature", default: (:))
  block(above: line-height, breakable: false, {
    if data.at("closing", default: "") != "" { data.closing }
    if sig.at("company", default: "") != "" {
      linebreak()
      sig.company
    }
    if sig.at("image", default: "") not in (none, "") {
      block(above: 2mm, below: 2mm, image(sig.image, height: 3 * line-height))
    } else {
      v(3 * line-height)
    }
    lines-of((sig.at("name", default: ""), sig.at("title", default: "")))
  })
  }

  // Anlagen und Verteiler
  let enclosures = data.at("enclosures", default: ())
  if enclosures.len() > 0 {
    block(above: line-height, breakable: false, {
      text(weight: "semibold", if enclosures.len() == 1 { "Anlage" } else { "Anlagen" })
      linebreak()
      lines-of(enclosures)
    })
  }
  let copies = data.at("copies", default: ())
  if copies.len() > 0 {
    block(above: line-height, breakable: false, {
      text(weight: "semibold", "Verteiler")
      linebreak()
      lines-of(copies)
    })
  }
}
