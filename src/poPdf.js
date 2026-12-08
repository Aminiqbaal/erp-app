import { PDFDocument, StandardFonts, rgb } from 'pdf-lib';

/* ------------------------------------------------------------------ */
/* Template bawaan & contoh data                                       */
/* ------------------------------------------------------------------ */

// Satu mesin PDF untuk dua jenis dokumen: 'po' (Purchase Order) dan 'so' (Sales Order).
// Skema template sama; yang beda hanya label bawaan dan nama field data dokumen.
export const DOC_KINDS = {
  po: {
    name: 'Purchase Order',
    short: 'PO',
    title: 'PURCHASE ORDER',
    partyBlock: 'Kepada (Supplier)',
    meta: { poNumber: 'No. PO', orderDate: 'Tanggal PO', expectedDate: 'Tgl. Kedatangan', createdBy: 'Dibuat oleh' },
    signatures: ['Dibuat oleh', 'Disetujui oleh', 'Supplier'],
    terms:
      '1. Barang harus sesuai dengan spesifikasi pada pesanan ini.\n2. Barang yang rusak atau tidak sesuai dapat dikembalikan.\n3. Mohon cantumkan nomor PO pada surat jalan dan faktur.',
  },
  so: {
    name: 'Sales Order',
    short: 'SO',
    title: 'SALES ORDER',
    partyBlock: 'Kepada (Customer)',
    meta: { poNumber: 'No. SO', orderDate: 'Tanggal SO', expectedDate: 'Tgl. Pengiriman', createdBy: 'Dibuat oleh' },
    signatures: ['Dibuat oleh', 'Disetujui oleh', 'Diterima oleh'],
    terms:
      '1. Barang yang sudah diterima dalam kondisi baik tidak dapat dikembalikan.\n2. Komplain atas kekurangan/kerusakan maksimal 2 hari setelah barang diterima.\n3. Pembayaran sesuai kesepakatan yang tercantum pada dokumen ini.',
  },
};

// Catatan: key 'poNumber' dipakai untuk nomor dokumen di kedua jenis (data lama tetap kompatibel).
export const metaDefaultsFor = (kind = 'po') => {
  const m = DOC_KINDS[kind].meta;
  return [
    { key: 'poNumber', label: m.poNumber, show: true },
    { key: 'orderDate', label: m.orderDate, show: true },
    { key: 'expectedDate', label: m.expectedDate, show: true },
    { key: 'createdBy', label: m.createdBy, show: false },
  ];
};

export const PO_COLUMN_DEFAULTS = [
  { key: 'no', label: 'No', show: true },
  { key: 'name', label: 'Nama Produk', show: true },
  { key: 'sku', label: 'SKU', show: true },
  { key: 'productType', label: 'Tipe', show: false },
  { key: 'qty', label: 'Qty', show: true },
  { key: 'price', label: 'Harga Satuan', show: true },
  { key: 'subtotal', label: 'Subtotal', show: true },
];

export const defaultTemplateFor = (kind = 'po') => {
  const k = DOC_KINDS[kind];
  return {
    name: 'Template Standar',
    isDefault: false,
    paper: 'A4',
    orientation: 'portrait',
    accentColor: '#d32f2f',
    title: k.title,
    currencyPrefix: 'Rp',
    footer: 'Dokumen ini dibuat oleh ERP System.',
    company: { show: true, name: 'Nama Perusahaan Anda', address: '', phone: '', email: '' },
    meta: metaDefaultsFor(kind),
    supplier: { show: true, label: k.partyBlock },
    columns: PO_COLUMN_DEFAULTS.map((c) => ({ ...c })),
    totals: { showSubtotal: true, showTax: true, showTotal: true },
    notes: { show: true, label: 'Catatan' },
    terms: { show: true, label: 'Syarat & Ketentuan', text: k.terms },
    signatures: { show: true, labels: [...k.signatures], names: ['{pembuat}', '', ''] },
  };
};

export const DEFAULT_PO_TEMPLATE = defaultTemplateFor('po');
export const DEFAULT_SO_TEMPLATE = defaultTemplateFor('so');

const SAMPLE_ITEMS = [
  { productId: 'a', name: 'Kertas HVS A4 80gr (1 rim)', sku: 'ATK-001', productType: 'Alat Tulis', qty: 20, price: 52000, subtotal: 1040000 },
  { productId: 'b', name: 'Tinta Printer Hitam Original Kapasitas Besar 70ml', sku: 'PRN-014', productType: 'Printer', qty: 6, price: 185000, subtotal: 1110000 },
  { productId: 'c', name: 'Map Plastik Folio', sku: 'ATK-017', productType: 'Alat Tulis', qty: 100, price: 3500, subtotal: 350000 },
];

export const SAMPLE_PO = {
  poNumber: 'PO-202610-0001',
  supplierName: 'PT Sumber Makmur Sejahtera',
  supplierAddress: 'Jl. Contoh Raya No. 123, Jakarta Selatan 12345',
  supplierPhone: '021-5551234',
  orderDate: '2026-10-21',
  expectedDate: '2026-10-28',
  notes: 'Mohon kirim sebelum pukul 15.00 WIB. Hubungi kami bila ada barang yang kosong.',
  taxPercent: 11,
  createdByEmail: 'admin@perusahaan.com',
  items: SAMPLE_ITEMS,
  subtotal: 2500000,
  taxAmount: 275000,
  total: 2775000,
};

export const SAMPLE_SO = {
  soNumber: 'SO-202610-0001',
  customerName: 'CV Maju Bersama',
  customerAddress: 'Jl. Pelanggan Setia No. 45, Bandung 40111',
  customerPhone: '022-7771234',
  orderDate: '2026-10-21',
  deliveryDate: '2026-10-25',
  notes: 'Barang dikirim ke gudang customer. Mohon konfirmasi saat barang diterima.',
  taxPercent: 11,
  createdByEmail: 'admin@perusahaan.com',
  items: SAMPLE_ITEMS,
  subtotal: 2500000,
  taxAmount: 275000,
  total: 2775000,
};

// Penyeragaman nama field data dokumen agar generator tidak peduli jenisnya.
const normalizeDoc = (doc, kind) =>
  kind === 'so'
    ? { ...doc, _number: doc.soNumber, _partyName: doc.customerName, _partyAddress: doc.customerAddress, _partyPhone: doc.customerPhone, _expectedDate: doc.deliveryDate }
    : { ...doc, _number: doc.poNumber, _partyName: doc.supplierName, _partyAddress: doc.supplierAddress, _partyPhone: doc.supplierPhone, _expectedDate: doc.expectedDate };

const mergeList = (list, defs) => {
  if (!Array.isArray(list) || list.length === 0) return defs.map((d) => ({ ...d }));
  const known = list.filter((x) => defs.some((d) => d.key === x.key)).map((x) => ({ ...x }));
  const missing = defs.filter((d) => !known.some((k) => k.key === d.key)).map((d) => ({ ...d, show: false }));
  return [...known, ...missing];
};

// labels & names selalu sejajar; template lama (tanpa names) mendapat nama kosong.
const mergeSignatures = (src, def) => {
  const labels = Array.isArray(src?.labels) ? src.labels : [...def.labels];
  const names = Array.isArray(src?.names) ? src.names : Array.isArray(src?.labels) ? [] : [...def.names];
  return { show: src?.show ?? def.show, labels, names: labels.map((_, i) => names[i] ?? '') };
};

/** Melengkapi template (mis. dari Firestore versi lama) dengan nilai bawaan. */
export function mergeTemplate(t, kind = 'po') {
  const src = t || {};
  const d = defaultTemplateFor(kind);
  return {
    ...d,
    ...src,
    company: { ...d.company, ...(src.company || {}) },
    meta: mergeList(src.meta, metaDefaultsFor(kind)),
    supplier: { ...d.supplier, ...(src.supplier || {}) },
    columns: mergeList(src.columns, PO_COLUMN_DEFAULTS),
    totals: { ...d.totals, ...(src.totals || {}) },
    notes: { ...d.notes, ...(src.notes || {}) },
    terms: { ...d.terms, ...(src.terms || {}) },
    signatures: mergeSignatures(src.signatures, d.signatures),
  };
}

/* ------------------------------------------------------------------ */
/* Helper format                                                       */
/* ------------------------------------------------------------------ */

const num = (n) => Number(n || 0).toLocaleString('id-ID', { maximumFractionDigits: 2 });

const fmtDate = (s) => {
  if (!s) return '-';
  const m = /^(\d{4})-(\d{2})-(\d{2})$/.exec(s);
  if (!m) return s;
  return new Date(+m[1], +m[2] - 1, +m[3]).toLocaleDateString('id-ID', {
    day: 'numeric',
    month: 'long',
    year: 'numeric',
  });
};

const hexToRgb = (hex) => {
  const m = /^#?([0-9a-f]{6})$/i.exec(hex || '');
  const v = m ? parseInt(m[1], 16) : 0xd32f2f;
  return rgb(((v >> 16) & 255) / 255, ((v >> 8) & 255) / 255, (v & 255) / 255);
};

const GRAY = rgb(0.4, 0.4, 0.4);
const DARK = rgb(0.1, 0.1, 0.1);
const LINE = rgb(0.85, 0.85, 0.85);
const ZEBRA = rgb(0.965, 0.965, 0.965);
const WHITE = rgb(1, 1, 1);

const PAPER = { A4: [595.28, 841.89], Letter: [612, 792] };

/* ------------------------------------------------------------------ */
/* Generator                                                           */
/* ------------------------------------------------------------------ */

/**
 * Membuat PDF dari data PO + template.
 * @returns {Promise<Uint8Array>}
 */
export async function generateDocPdf(rawDoc, templateInput, kind = 'po') {
  const po = normalizeDoc(rawDoc, kind);
  const tpl = mergeTemplate(templateInput, kind);
  const accent = hexToRgb(tpl.accentColor);

  const doc = await PDFDocument.create();
  const font = await doc.embedFont(StandardFonts.Helvetica);
  const bold = await doc.embedFont(StandardFonts.HelveticaBold);

  // Font standar hanya mendukung WinAnsi; karakter lain diganti '?' agar tidak error.
  const allowed = new Set(font.getCharacterSet());
  const safe = (s) =>
    Array.from(String(s ?? '').replace(/\t/g, ' '))
      .map((ch) => (ch === '\n' || allowed.has(ch.codePointAt(0)) ? ch : '?'))
      .join('');

  let [pw, ph] = PAPER[tpl.paper] || PAPER.A4;
  if (tpl.orientation === 'landscape') [pw, ph] = [ph, pw];

  const M = 40; // margin
  const contentW = pw - M * 2;
  const bottomLimit = ph - 55; // sisakan ruang footer
  const PAD = 5;

  let page = null;
  let y = 0; // jarak dari atas halaman

  const newPage = () => {
    page = doc.addPage([pw, ph]);
    y = M;
  };

  const widthOf = (s, size, f = font) => f.widthOfTextAtSize(s, size);

  const wrap = (text, size, maxW, f = font) => {
    const out = [];
    for (const para of safe(text).split('\n')) {
      if (para.trim() === '') {
        out.push('');
        continue;
      }
      let line = '';
      for (const word of para.split(/\s+/).filter(Boolean)) {
        const test = line ? `${line} ${word}` : word;
        if (widthOf(test, size, f) <= maxW) {
          line = test;
          continue;
        }
        if (line) out.push(line);
        if (widthOf(word, size, f) <= maxW) {
          line = word;
        } else {
          // kata lebih panjang dari kolom: potong per karakter
          let chunk = '';
          for (const ch of word) {
            if (chunk && widthOf(chunk + ch, size, f) > maxW) {
              out.push(chunk);
              chunk = ch;
            } else chunk += ch;
          }
          line = chunk;
        }
      }
      out.push(line);
    }
    return out;
  };

  // Gambar satu baris teks; yTop = batas atas baris.
  const drawText = (str, x, yTop, size, f = font, color = DARK, align = 'left', boxW = 0) => {
    const s = safe(str);
    let px = x;
    if (align === 'right') px = x + boxW - widthOf(s, size, f);
    else if (align === 'center') px = x + (boxW - widthOf(s, size, f)) / 2;
    page.drawText(s, { x: px, y: ph - yTop - size, size, font: f, color });
  };

  const hLine = (yTop, x1, x2, thickness = 0.6, color = LINE) =>
    page.drawLine({ start: { x: x1, y: ph - yTop }, end: { x: x2, y: ph - yTop }, thickness, color });

  const ensure = (h) => {
    if (y + h > bottomLimit) newPage();
  };

  newPage();

  /* ---------- Header: perusahaan (kiri) & judul (kanan) ---------- */
  let leftY = y;
  if (tpl.company.show) {
    const colW = contentW * 0.58;
    if (tpl.company.name) {
      for (const l of wrap(tpl.company.name, 14, colW, bold)) {
        drawText(l, M, leftY, 14, bold);
        leftY += 18;
      }
    }
    const info = [tpl.company.address, tpl.company.phone && `Telp: ${tpl.company.phone}`, tpl.company.email && `Email: ${tpl.company.email}`]
      .filter(Boolean)
      .join('\n');
    if (info) {
      for (const l of wrap(info, 9, colW)) {
        drawText(l, M, leftY, 9, font, GRAY);
        leftY += 12;
      }
    }
  }
  let rightY = y;
  if (tpl.title) {
    drawText(tpl.title, M, rightY, 22, bold, accent, 'right', contentW);
    rightY += 28;
  }
  y = Math.max(leftY, rightY, y + 24) + 8;
  hLine(y, M, M + contentW, 1.5, accent);
  y += 16;

  /* ---------- Supplier (kiri) & info dokumen (kanan) ---------- */
  const infoTop = y;
  let sy = infoTop;
  if (tpl.supplier.show) {
    const colW = contentW * 0.5 - 10;
    drawText(safe(tpl.supplier.label).toUpperCase(), M, sy, 8.5, bold, accent);
    sy += 14;
    for (const l of wrap(po._partyName || '-', 11, colW, bold)) {
      drawText(l, M, sy, 11, bold);
      sy += 15;
    }
    const sup = [po._partyAddress, po._partyPhone && `Telp: ${po._partyPhone}`].filter(Boolean).join('\n');
    for (const l of wrap(sup, 9, colW)) {
      drawText(l, M, sy, 9, font, DARK);
      sy += 12;
    }
  }
  let my = infoTop;
  const metaRows = tpl.meta.filter((m) => m.show);
  if (metaRows.length) {
    const rightW = contentW * 0.44;
    const rx = M + contentW - rightW;
    const labelW = 95;
    const values = {
      poNumber: po._number || '-',
      orderDate: fmtDate(po.orderDate),
      expectedDate: fmtDate(po._expectedDate),
      createdBy: po.createdByEmail || '-',
    };
    for (const m of metaRows) {
      drawText(m.label, rx, my, 9, font, GRAY);
      const lines = wrap(values[m.key] ?? '-', 9.5, rightW - labelW - 8, bold);
      lines.forEach((l, i) => drawText(l, rx + labelW, my + i * 12.5, 9.5, bold));
      my += Math.max(lines.length, 1) * 12.5 + 2;
    }
  }
  y = Math.max(sy, my, infoTop) + 14;

  /* ---------- Tabel produk ---------- */
  const cols = tpl.columns.filter((c) => c.show);
  const items = Array.isArray(po.items) ? po.items : [];
  const cellText = (key, it, idx) => {
    switch (key) {
      case 'no':
        return String(idx + 1);
      case 'name':
        return it.name || '-';
      case 'sku':
        return it.sku || '-';
      case 'productType':
        return it.productType || '-';
      case 'qty':
        return num(it.qty);
      case 'price':
        return num(it.price);
      case 'subtotal':
        return num(it.subtotal);
      default:
        return '';
    }
  };
  const ALIGN = { no: 'center', qty: 'center', price: 'right', subtotal: 'right' };
  const FIXED_MIN = { no: 24, qty: 34, price: 60, subtotal: 66 };
  const TEXT_WEIGHT = { name: 3, sku: 1.2, productType: 1.2 };
  const TS = 9; // ukuran font tabel
  const LH = 11.5;

  // lebar kolom: angka mengikuti isi, kolom teks berbagi sisa ruang
  const widths = cols.map((c) => {
    if (!(c.key in FIXED_MIN)) return 0;
    let w = widthOf(safe(c.label), TS, bold);
    items.forEach((it, i) => {
      w = Math.max(w, widthOf(safe(cellText(c.key, it, i)), TS));
    });
    return Math.max(FIXED_MIN[c.key], w + PAD * 2 + 2);
  });
  const fixedSum = widths.reduce((a, b) => a + b, 0);
  const textIdx = cols.map((c, i) => (c.key in FIXED_MIN ? -1 : i)).filter((i) => i >= 0);
  if (textIdx.length) {
    const weightSum = textIdx.reduce((a, i) => a + (TEXT_WEIGHT[cols[i].key] || 1), 0);
    const remaining = Math.max(contentW - fixedSum, 50 * textIdx.length);
    textIdx.forEach((i) => {
      widths[i] = (remaining * (TEXT_WEIGHT[cols[i].key] || 1)) / weightSum;
    });
  }
  const sumW = widths.reduce((a, b) => a + b, 0) || 1;
  const scale = contentW / sumW;
  for (let i = 0; i < widths.length; i++) widths[i] *= scale;
  const xs = widths.reduce((acc, w, i) => [...acc, i === 0 ? M : acc[i - 1] + widths[i - 1]], []);

  const drawTableHeader = () => {
    const lines = cols.map((c, i) => wrap(c.label, TS, widths[i] - PAD * 2, bold));
    const h = Math.max(...lines.map((l) => l.length), 1) * LH + PAD * 2;
    ensure(h + LH * 2 + PAD * 2);
    page.drawRectangle({ x: M, y: ph - y - h, width: contentW, height: h, color: accent });
    cols.forEach((c, i) => {
      lines[i].forEach((l, li) =>
        drawText(l, xs[i] + PAD, y + PAD + li * LH, TS, bold, WHITE, ALIGN[c.key] || 'left', widths[i] - PAD * 2),
      );
    });
    y += h;
  };

  drawTableHeader();
  items.forEach((it, idx) => {
    const cells = cols.map((c, i) => wrap(cellText(c.key, it, idx), TS, widths[i] - PAD * 2));
    const h = Math.max(...cells.map((l) => l.length), 1) * LH + PAD * 2;
    if (y + h > bottomLimit) {
      newPage();
      drawTableHeader();
    }
    if (idx % 2 === 1) page.drawRectangle({ x: M, y: ph - y - h, width: contentW, height: h, color: ZEBRA });
    cols.forEach((c, i) => {
      cells[i].forEach((l, li) =>
        drawText(l, xs[i] + PAD, y + PAD + li * LH, TS, font, DARK, ALIGN[c.key] || 'left', widths[i] - PAD * 2),
      );
    });
    y += h;
    hLine(y, M, M + contentW);
  });
  if (items.length === 0) {
    drawText('Tidak ada item.', M + PAD, y + PAD, TS, font, GRAY);
    y += LH + PAD * 2;
  }
  y += 12;

  /* ---------- Total ---------- */
  const money = (n) => `${tpl.currencyPrefix ? `${tpl.currencyPrefix} ` : ''}${num(n)}`;
  const totalRows = [];
  if (tpl.totals.showSubtotal) totalRows.push({ label: 'Subtotal', value: money(po.subtotal) });
  if (tpl.totals.showTax && Number(po.taxAmount) > 0)
    totalRows.push({ label: `Pajak (${num(po.taxPercent)}%)`, value: money(po.taxAmount) });
  if (tpl.totals.showTotal) totalRows.push({ label: 'TOTAL', value: money(po.total), strong: true });
  if (totalRows.length) {
    const bw = Math.min(250, contentW);
    const bx = M + contentW - bw;
    ensure(totalRows.length * 18 + 10);
    totalRows.forEach((r) => {
      if (r.strong) {
        hLine(y - 2, bx, bx + bw, 1, accent);
        drawText(r.label, bx, y + 3, 11, bold, accent);
        drawText(r.value, bx, y + 3, 11, bold, accent, 'right', bw);
        y += 20;
      } else {
        drawText(r.label, bx, y, 9.5, font, GRAY);
        drawText(r.value, bx, y, 9.5, bold, DARK, 'right', bw);
        y += 16;
      }
    });
    y += 8;
  }

  /* ---------- Catatan & Syarat ---------- */
  const paragraph = (label, text) => {
    const lines = wrap(text, 9, contentW);
    ensure(14 + 12 * Math.min(lines.length, 2) + 8);
    drawText(label, M, y, 10, bold, accent);
    y += 15;
    for (const l of lines) {
      ensure(12);
      drawText(l, M, y, 9, font, DARK);
      y += 12;
    }
    y += 10;
  };
  if (tpl.notes.show && po.notes) paragraph(tpl.notes.label || 'Catatan', po.notes);
  if (tpl.terms.show && tpl.terms.text) paragraph(tpl.terms.label || 'Syarat & Ketentuan', tpl.terms.text);

  /* ---------- Tanda tangan + nama terang ---------- */
  // "{pembuat}" pada nama terang diganti dengan pembuat PO.
  const sigs = tpl.signatures.show
    ? tpl.signatures.labels
        .map((label, i) => ({ label, name: (tpl.signatures.names[i] || '').replace(/\{pembuat\}/gi, po.createdByEmail || '').trim() }))
        .filter((x) => x.label && x.label.trim())
    : [];
  if (sigs.length) {
    const blockH = 110;
    ensure(blockH + 10);
    y += 10;
    const bw = contentW / sigs.length;
    sigs.forEach((sg, i) => {
      const bx = M + i * bw;
      drawText(sg.label, bx, y, 9.5, font, DARK, 'center', bw);
      hLine(y + 68, bx + 22, bx + bw - 22, 0.8, DARK);
      if (sg.name) {
        wrap(`(${sg.name})`, 9.5, bw - 30, bold)
          .slice(0, 3)
          .forEach((l, li) => drawText(l, bx, y + 74 + li * 12, 9.5, bold, DARK, 'center', bw));
      }
    });
    y += blockH;
  }

  /* ---------- Footer & nomor halaman ---------- */
  const pages = doc.getPages();
  pages.forEach((p, i) => {
    const fy = 26; // koordinat PDF dihitung dari bawah halaman
    p.drawLine({ start: { x: M, y: fy + 12 }, end: { x: M + contentW, y: fy + 12 }, thickness: 0.6, color: LINE });
    if (tpl.footer) p.drawText(safe(tpl.footer).split('\n')[0], { x: M, y: fy, size: 8, font, color: GRAY });
    const label = `Halaman ${i + 1} / ${pages.length}`;
    p.drawText(label, { x: M + contentW - widthOf(label, 8), y: fy, size: 8, font, color: GRAY });
  });

  doc.setTitle(`${tpl.title || DOC_KINDS[kind].name} ${po._number || ''}`.trim());
  doc.setProducer('ERP System');
  return doc.save();
}

/** Kompatibilitas: PDF Purchase Order. */
export const generatePoPdf = (po, template) => generateDocPdf(po, template, 'po');
