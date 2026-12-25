#let d = json("data.json")

#let is-cert = d.kind == "certificate"
#let title-text = if is-cert { "宿泊証明書" } else { "領収書" }
#let number-display = if d.number == "" { "発行時に採番" } else { d.number }

#let body-font = if d.design == "contemporary" { "BIZ UDPGothic" } else { "BIZ UDPMincho" }
#let title-weight = if d.design == "contemporary" { "bold" } else { "regular" }

#let ink = if d.design == "japanese" { rgb("#211d18") } else { rgb("#1b1a18") }
#let accent = if d.design == "classic" {
  rgb("#8a6d1f")
} else if d.design == "japanese" {
  rgb("#332b22")
} else {
  rgb("#17324d")
}
#let muted = if d.design == "japanese" { rgb("#5b5145") } else { rgb("#5c5a56") }
#let navy = rgb("#17324d")
#let cream = rgb("#f6f0df")
#let white = rgb("#ffffff")

#set page(
  paper: "a4",
  margin: (x: 15mm, y: 14mm),
  fill: if d.design == "japanese" { cream } else { white },
)
#set text(font: body-font, fill: ink, size: 11pt, lang: "ja")
#set par(leading: 0.85em, spacing: 1em, justify: false)

#let fmt-yen(n) = {
  let s = str(n)
  let sign = ""
  let digits = s
  if s.starts-with("-") {
    sign = "-"
    digits = s.slice(1)
  }
  let out = ""
  let len = digits.len()
  for i in range(len) {
    if i > 0 and calc.rem(len - i, 3) == 0 {
      out = out + ","
    }
    out = out + digits.at(i)
  }
  sign + "¥" + out
}

#let fmt-rate(r) = if r == none { "対象外" } else { str(r) + "%" }
#let fmt-rate-mark(r, reduced) = {
  let base = if r == none { "対象外" } else { str(r) + "%" }
  if reduced { base + "※" } else { base }
}

// Shrink data text to fit its box; strings are always rendered verbatim.
#let fit-text(s, max-w: 150mm, max-h: 20mm, start: 12pt, min: 8pt, weight: "regular", max-lines: 0) = context {
  let size = start
  while size >= min - 0.01pt {
    let body = text(size: size, weight: weight, s)
    let blk = block(width: max-w, par(leading: 0.85em, body))
    let m = measure(blk)
    let ok = m.height <= max-h + 0.2pt
    if max-lines > 0 {
      ok = ok and m.height <= max-lines * size * 1.55 + 1pt
    }
    if ok {
      return body
    }
    size = size - 0.5pt
  }
  panic("DOCUMENT_OVERFLOW")
}

#let name-box = {
  let content = fit-text(
    d.recipient + "　" + d.honorific,
    max-w: 152mm,
    max-h: 24mm,
    start: 15pt,
    min: 8pt,
    max-lines: 3,
  )
  block(width: 154mm, stroke: (bottom: 0.7pt + ink), inset: (bottom: 2.5pt))[#content]
}

#let invoice-block() = {
  let lines = if d.lines == none { () } else { d.lines }
  let totals = if d.totals == none { () } else { d.totals }
  let line-cells = ()
  for l in lines {
    line-cells.push([#(l.name)])
    line-cells.push(if l.reduced [※] else [])
    line-cells.push([#fmt-rate(l.rate)])
    line-cells.push([#fmt-yen(l.amount)])
  }
  let total-cells = ()
  for t in totals {
    total-cells.push([#fmt-rate-mark(t.rate, t.reduced)])
    total-cells.push([#fmt-yen(t.amount)])
    total-cells.push([#fmt-yen(t.tax)])
  }
  [
    #v(4mm)
    #text(size: 10pt, weight: title-weight, fill: accent)[税率別内訳]
    #v(1.5mm)
    #table(
      columns: (1fr, 2.5em, 5em, 8em),
      align: (left, center, right, right),
      stroke: (x, y) => (bottom: 0.3pt + muted),
      inset: (x: 2pt, y: 4pt),
      table.header([*区分名*], [*軽減*], [*税率*], [*税込金額*]),
      ..line-cells,
    )
    #v(2mm)
    #table(
      columns: (1fr, 1fr, 1fr),
      align: (left, right, right),
      stroke: (x, y) => (bottom: 0.3pt + muted),
      inset: (x: 2pt, y: 4pt),
      table.header([*税率*], [*税込金額*], [*消費税額*]),
      ..total-cells,
    )
    #v(1.5mm)
    #text(size: 8.5pt, fill: muted)[※は軽減税率対象]
  ]
}

#let issuer-block() = [
  #text(size: 12pt, weight: title-weight)[#(d.facility)]
  #linebreak()
  #fit-text(d.issuer, max-w: 95mm, max-h: 16mm, start: 10.5pt, min: 8pt)
  #linebreak()
  #fit-text(d.address, max-w: 110mm, max-h: 16mm, start: 9pt, min: 8pt)
  #linebreak()
  #text(size: 9pt)[#(d.phone)]
  #if not is-cert and d.invoice [
    #linebreak()
    #text(size: 9pt)[登録番号 #(d.registration_no)]
  ]
]

#let receipt-core() = [
  #name-box
  #v(6mm)
  #align(center)[
    #text(size: 32pt, weight: title-weight)[#fmt-yen(d.amount)]
    #h(3mm)
    #text(size: 12pt)[#("税込")]
  ]
  #v(4mm)
  #fit-text(
    if d.note == "" { "但し" } else { "但し " + d.note },
    max-w: 154mm,
    max-h: 28mm,
    start: 11pt,
    min: 8pt,
  )
  #v(3mm)
  #grid(
    columns: (auto, 1fr),
    column-gutter: 3mm,
    [受領日], [#(d.paid_on)],
  )
  #v(1mm)
  #grid(
    columns: (auto, 1fr),
    column-gutter: 3mm,
    [ご利用期間], [#(d.stay_period)],
  )
  #if d.invoice { invoice-block() }
  #v(8mm)
  #align(right)[
    #issuer-block()
  ]
]

#let certificate-core() = [
  #name-box
  #v(7mm)
  #text(size: 11pt, weight: title-weight, fill: accent)[宿泊期間]
  #v(2mm)
  #grid(
    columns: (auto, 1fr),
    column-gutter: 3mm,
    [到着日], [#(d.check_in)],
  )
  #v(1mm)
  #grid(
    columns: (auto, 1fr),
    column-gutter: 3mm,
    [出発日], [#(d.check_out)],
  )
  #v(8mm)
  #fit-text(d.text, max-w: 154mm, max-h: 105mm, start: 12pt, min: 8pt)
  #v(9mm)
  #align(right)[
    #issuer-block()
  ]
]

#let core = if is-cert { certificate-core() } else { receipt-core() }

#let classic-main = [
  #align(center)[
    #text(size: 24pt, weight: title-weight, fill: accent)[#(title-text)]
  ]
  #v(3mm)
  #grid(
    columns: (1fr, auto),
    column-gutter: 4mm,
    [番号: #(number-display)],
    [発行日: #(d.issued_on)],
  )
  #v(5mm)
  #core
]

#let japanese-main = [
  #align(center)[
    #text(size: 24pt, weight: title-weight, fill: ink)[#(title-text)]
  ]
  #v(3mm)
  #grid(
    columns: (1fr, auto),
    column-gutter: 4mm,
    [番号: #(number-display)],
    [発行日: #(d.issued_on)],
  )
  #v(5mm)
  #core
]

#let contemporary-band = block(
  width: 176mm,
  height: 20mm,
  fill: navy,
  inset: (x: 7mm, y: 4mm),
)[
  #grid(
    columns: (1fr, auto),
    align: (left + horizon, right + horizon),
    text(font: "BIZ UDPGothic", size: 20pt, weight: "bold", fill: white, title-text),
    align(right)[
      #text(font: "BIZ UDPGothic", size: 8.5pt, fill: white)[#(number-display)]
      #linebreak()
      #text(font: "BIZ UDPGothic", size: 8.5pt, fill: white)[#(d.issued_on)]
    ],
  )
]

#let classic-frame(body) = block(
  width: 176mm,
  height: 258mm,
  stroke: 1.4pt + accent,
  inset: 2pt,
  radius: 0pt,
)[
  #align(center + horizon, block(
    width: 172mm,
    height: 254mm,
    stroke: 0.6pt + accent,
    inset: 8mm,
  )[
    #align(top + left)[#body]
  ])
]

#let japanese-frame(body) = block(
  width: 176mm,
  height: 258mm,
  inset: 8mm,
)[
  #place(top + left, line(length: 28mm, stroke: 0.8pt + ink))
  #place(top + right, line(length: 28mm, stroke: 0.8pt + ink))
  #place(bottom + left, line(length: 28mm, stroke: 0.8pt + ink))
  #place(bottom + right, line(length: 28mm, stroke: 0.8pt + ink))
  #place(top + left, dx: 3mm, dy: 2mm, line(length: 18mm, stroke: 0.4pt + ink))
  #place(top + right, dx: -3mm, dy: 2mm, line(length: 18mm, stroke: 0.4pt + ink))
  #place(bottom + left, dx: 3mm, dy: -2mm, line(length: 18mm, stroke: 0.4pt + ink))
  #place(bottom + right, dx: -3mm, dy: -2mm, line(length: 18mm, stroke: 0.4pt + ink))
  #body
]

#let contemporary-frame(body) = block(
  width: 176mm,
  height: 258mm,
  clip: true,
)[
  #contemporary-band
  #block(
    width: 176mm,
    height: 238mm,
    inset: (x: 8mm, y: 7mm),
  )[
    #body
  ]
]

#let main-size-h = if d.design == "contemporary" { 222mm } else { 234mm }
#let main = if d.design == "contemporary" {
  core
} else if d.design == "japanese" {
  japanese-main
} else {
  classic-main
}
#context {
  if measure(block(width: 154mm, main)).height > main-size-h {
    panic("DOCUMENT_OVERFLOW")
  }
}

#if d.design == "classic" { classic-frame(main) }
#if d.design == "japanese" { japanese-frame(main) }
#if d.design == "contemporary" { contemporary-frame(main) }

#if d.number == "" {
  place(
    center + horizon,
    rotate(-32deg, text(size: 110pt, weight: "bold", fill: rgb(0, 0, 0, 16%), "見本")),
  )
}
