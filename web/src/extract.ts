// Mock "AI" for the booking chat: deterministic rules standing in for the real extractor.
// It only proposes field values with the text they came from; card numbers are masked and never proposed.
export type Field = "name" | "kana" | "phone" | "email" | "checkIn" | "checkOut" | "adults" | "children" | "roomType" | "arrival" | "parking" | "breakfast" | "dinner" | "notes";
export type Extraction = { values: Partial<Record<Field, string>>; evidence: Partial<Record<Field, string>>; text: string; warnings: string[] };

const ROOM_ALIASES: [RegExp, string][] = [
  [/和洋室/, "和洋室"],
  [/和室/, "和室"],
  [/(洋室)?ツイン/, "洋室ツイン"],
  [/(洋室)?シングル/, "洋室シングル"],
];
const pad = (n: number) => String(n).padStart(2, "0");
const toDate = (today: string, m: number, d: number) => {
  // Dates without a year are the next occurrence on or after today.
  const year = Number(today.slice(0, 4));
  const iso = `${year}-${pad(m)}-${pad(d)}`;
  return iso < today ? `${year + 1}-${pad(m)}-${pad(d)}` : iso;
};
const plusDays = (iso: string, n: number) => new Date(Date.parse(iso) + n * 86_400_000).toISOString().slice(0, 10);

function service(text: string, word: string): [string, string] | undefined {
  const m = text.match(new RegExp(`${word}[はも]?[^。、\\n]{0,8}?(不要|いらない|なし|無し|なしで|結構)`));
  if (m) return ["NO", m[0]];
  const u = text.match(new RegExp(`${word}[はも]?[^。、\\n]{0,6}?(未定|検討中|わからない)`));
  if (u) return ["UNKNOWN", u[0]];
  const y = text.match(new RegExp(`${word}[はも]?[^。、\\n]{0,8}?(あり|有り|付き|つき|必要|お願い|希望|\\d+\\s?(名|台|人))|${word}付き`));
  if (y) return ["YES", y[0]];
  return undefined;
}

export function extract(input: string, ctx: { today: string; checkIn?: string }): Extraction {
  const values: Extraction["values"] = {};
  const evidence: Extraction["evidence"] = {};
  const warnings: string[] = [];
  const set = (k: Field, v: string, ev: string) => {
    values[k] = v;
    evidence[k] = ev;
  };

  // Mask card-like digit runs first so no later rule (phone) can pick them up.
  let text = input.normalize("NFKC");
  if (/\d{4}[ -]?\d{4}[ -]?\d{4}[ -]?\d{2,4}/.test(text)) {
    text = text.replace(/\d{4}[ -]?\d{4}[ -]?\d{4}[ -]?\d{2,4}/g, "●●●● ●●●● ●●●● ●●●●");
    warnings.push("カード番号らしき数字を伏字にしました。予約には保存しません");
  }

  const dates = [...text.matchAll(/(\d{1,2})月(\d{1,2})日|(?<![\d-])(\d{1,2})\/(\d{1,2})(?![\d/])/g)];
  if (dates[0]) set("checkIn", toDate(ctx.today, Number(dates[0][1] ?? dates[0][3]), Number(dates[0][2] ?? dates[0][4])), dates[0][0]);
  if (dates[1]) set("checkOut", toDate(ctx.today, Number(dates[1][1] ?? dates[1][3]), Number(dates[1][2] ?? dates[1][4])), dates[1][0]);
  const n = text.match(/(\d+)泊/);
  const base = values.checkIn ?? ctx.checkIn;
  if (n && base && !dates[1]) set("checkOut", plusDays(base, Number(n[1])), n[0]);

  const adults = text.match(/大人\s?(\d+)\s?(名|人)/) ?? (!/子(ども|供)\s?\d/.test(text) ? text.match(/(\d+)\s?(名|人)(で|様)?(?!分)/) : null);
  if (adults) set("adults", adults[1], adults[0]);
  const kids = text.match(/子(ども|供)\s?(\d+)\s?(名|人)/);
  if (kids) set("children", kids[2], kids[0]);

  for (const [re, type] of ROOM_ALIASES) {
    const m = text.match(re);
    if (m) { set("roomType", type, m[0]); break; }
  }

  const phone = text.match(/0\d{1,4}-\d{1,4}-\d{3,4}|0\d{9,10}/);
  if (phone) set("phone", phone[0], phone[0]);
  const email = text.match(/[\w.+-]+@[\w-]+\.[\w.]+/);
  if (email) set("email", email[0], email[0]);

  const time = text.match(/(\d{1,2})時(半)?(頃|ごろ|くらい)?|(\d{1,2}):(\d{2})/);
  if (time && /到着|着|チェックイン|頃|ごろ/.test(text)) {
    set("arrival", time[4] ? `${pad(Number(time[4]))}:${time[5]}` : `${pad(Number(time[1]))}:${time[2] ? "30" : "00"}`, time[0]);
  }

  for (const [k, word] of [["parking", "駐車場?"], ["breakfast", "朝食"], ["dinner", "夕食"]] as const) {
    const s = service(text, word);
    if (s) {
      set(k, s[0], s[1]);
      if (s[0] === "UNKNOWN") warnings.push(`${k === "parking" ? "駐車場" : k === "breakfast" ? "朝食" : "夕食"}は未定のため未確認のままにしました`);
    }
  }

  // The family/given split of a kanji name is not knowable from text, so it is kept as written.
  const withKana = text.match(/([一-龠々]{1,4}\s?[一-龠々]{1,4})[（(]([ァ-ヶー]+\s?[ァ-ヶー]+)[）)]/);
  if (withKana) {
    set("name", withKana[1], withKana[0]);
    set("kana", withKana[2], withKana[0]);
  } else {
    const kanji = text.match(/([一-龠々]{1,3})\s([一-龠々]{1,3})(様|さん|です)/);
    if (kanji) set("name", `${kanji[1]} ${kanji[2]}`, kanji[0]);
    const kana = text.match(/([ァ-ヶー]{2,})\s?([ァ-ヶー]{2,})?(様|さま)/);
    if (kana) set("kana", kana[2] ? `${kana[1]} ${kana[2]}` : kana[1], kana[0]);
  }

  const note = text.match(/(アレルギー[^。\n]*|[^。\n]*アレルギー[^。\n]*)/);
  if (note) set("notes", note[0].trim(), note[0].trim());

  return { values, evidence, text, warnings };
}
