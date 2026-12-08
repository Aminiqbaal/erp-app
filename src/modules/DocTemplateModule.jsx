import React, { useState, useEffect } from 'react';
import { api } from '../api';
import PdfPreviewModal from '../components/PdfPreviewModal';
import { DOC_KINDS, SAMPLE_PO, SAMPLE_SO, defaultTemplateFor, mergeTemplate } from '../poPdf';

// Field yang dikirim ke backend (id, createdAt, dst. tidak ikut).
const PAYLOAD_KEYS = [
  'name', 'isDefault', 'paper', 'orientation', 'accentColor', 'title', 'currencyPrefix', 'footer',
  'company', 'meta', 'supplier', 'columns', 'totals', 'notes', 'terms', 'signatures',
];
const PREVIEWS = {
  po: { ...SAMPLE_PO, poNumber: 'CONTOH-PO-0001' },
  so: { ...SAMPLE_SO, soNumber: 'CONTOH-SO-0001' },
};
const toPayload = (tpl) => Object.fromEntries(PAYLOAD_KEYS.map((k) => [k, tpl[k]]));

const box = { background: '#fff', border: '1px solid #ddd', borderRadius: '6px', padding: '14px', marginBottom: '14px' };
const inputStyle = { width: '100%', padding: '7px', boxSizing: 'border-box' };
const smallBtn = { border: '1px solid #bbb', background: '#fff', cursor: 'pointer', padding: '2px 7px', borderRadius: '3px' };

function Section({ title, children, right }) {
  return (
    <div style={box}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '10px' }}>
        <b style={{ color: '#333' }}>{title}</b>
        {right}
      </div>
      {children}
    </div>
  );
}

function Field({ label, children, basis = '48%' }) {
  return (
    <div style={{ flexBasis: basis, flexGrow: 1 }}>
      <label style={{ display: 'block', marginBottom: '4px', fontSize: '13px' }}><b>{label}</b></label>
      {children}
    </div>
  );
}

function Check({ checked, onChange, children }) {
  return (
    <label style={{ display: 'inline-flex', alignItems: 'center', gap: '6px', fontSize: '13px', cursor: 'pointer' }}>
      <input type="checkbox" checked={checked} onChange={(e) => onChange(e.target.checked)} />
      {children}
    </label>
  );
}

/**
 * Editor template report dokumen. kind: 'po' (Purchase Order) atau 'so' (Sales Order).
 * Skema template sama; tiap jenis punya daftar & template default sendiri.
 */
export default function DocTemplateModule({ kind = 'po' }) {
  const K = DOC_KINDS[kind];
  const endpoint = `/${kind}-templates`;
  const partyWord = kind === 'so' ? 'Customer' : 'Supplier';
  const [templates, setTemplates] = useState([]);
  const [loading, setLoading] = useState(true);
  const [showForm, setShowForm] = useState(false);
  const [editingId, setEditingId] = useState(null);
  const [tpl, setTpl] = useState(mergeTemplate(defaultTemplateFor(kind), kind));
  const [saving, setSaving] = useState(false);
  const [preview, setPreview] = useState(null); // template yang dipratinjau

  const fetchTemplates = async () => {
    try {
      setTemplates(await api.get(endpoint));
    } catch (error) {
      console.error('Gagal mengambil template:', error);
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    fetchTemplates();
  }, []);

  /* ---------- helper update state editor ---------- */
  const upd = (patch) => setTpl((p) => ({ ...p, ...patch }));
  const updSub = (key, patch) => setTpl((p) => ({ ...p, [key]: { ...p[key], ...patch } }));
  const updList = (key, idx, patch) =>
    setTpl((p) => ({ ...p, [key]: p[key].map((x, i) => (i === idx ? { ...x, ...patch } : x)) }));
  const moveItem = (key, idx, dir) =>
    setTpl((p) => {
      const to = idx + dir;
      if (to < 0 || to >= p[key].length) return p;
      const next = [...p[key]];
      [next[idx], next[to]] = [next[to], next[idx]];
      return { ...p, [key]: next };
    });
  const setSigLabel = (idx, v) =>
    updSub('signatures', { labels: tpl.signatures.labels.map((l, i) => (i === idx ? v : l)) });
  const setSigName = (idx, v) =>
    updSub('signatures', { names: tpl.signatures.names.map((n, i) => (i === idx ? v : n)) });
  const removeSig = (idx) =>
    updSub('signatures', {
      labels: tpl.signatures.labels.filter((_, j) => j !== idx),
      names: tpl.signatures.names.filter((_, j) => j !== idx),
    });
  const addSig = () =>
    updSub('signatures', { labels: [...tpl.signatures.labels, ''], names: [...tpl.signatures.names, ''] });

  /* ---------- aksi ---------- */
  const openNew = () => {
    setEditingId(null);
    setTpl(mergeTemplate({ ...defaultTemplateFor(kind), name: '' }, kind));
    setShowForm(true);
  };

  const openEdit = (t) => {
    setEditingId(t.id);
    setTpl(mergeTemplate(t, kind));
    setShowForm(true);
  };

  const closeForm = () => {
    setShowForm(false);
    setEditingId(null);
  };

  const handleSave = async (e) => {
    e.preventDefault();
    if (!tpl.name.trim()) {
      alert('Nama template wajib diisi!');
      return;
    }
    if (!tpl.columns.some((c) => c.show)) {
      alert('Minimal 1 kolom tabel harus ditampilkan!');
      return;
    }
    setSaving(true);
    try {
      if (editingId) await api.put(`${endpoint}/${editingId}`, toPayload(tpl));
      else await api.post(endpoint, toPayload(tpl));
      alert('Template berhasil disimpan!');
      closeForm();
      fetchTemplates();
    } catch (error) {
      console.error('Gagal menyimpan template:', error);
      alert(error.message);
    } finally {
      setSaving(false);
    }
  };

  const handleSetDefault = async (t) => {
    try {
      await api.put(`${endpoint}/${t.id}`, { ...toPayload(mergeTemplate(t, kind)), isDefault: true });
      fetchTemplates();
    } catch (error) {
      alert(error.message);
    }
  };

  const handleDelete = async (t) => {
    if (!window.confirm(`Hapus template "${t.name}"?`)) return;
    try {
      await api.del(`${endpoint}/${t.id}`);
      fetchTemplates();
    } catch (error) {
      alert(error.message);
    }
  };

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        <h2 style={{ color: '#000', margin: 0 }}>Template Report {K.short}</h2>
        <button
          onClick={openNew}
          style={{ background: '#007bff', color: 'white', border: 'none', padding: '8px 12px', borderRadius: '4px', cursor: 'pointer', fontWeight: 'bold' }}
        >
          ➕ Buat Template
        </button>
      </div>
      <p style={{ fontSize: '13px', color: '#666' }}>
        Template menentukan isi PDF {K.name}: kop perusahaan, info dokumen, kolom tabel, total, catatan, syarat & ketentuan, tanda tangan, dan footer.
        Template bertanda <b>Default</b> dipilih otomatis saat membuat PDF. Hanya admin yang dapat mengubah template.
      </p>

      {showForm && (
        <form onSubmit={handleSave} style={{ background: '#f9f9f9', padding: '20px', margin: '15px 0 20px', borderRadius: '8px', border: editingId ? '2px solid #ffc107' : '1px solid #ddd' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h3 style={{ marginTop: 0 }}>{editingId ? 'Edit Template' : 'Template Baru'}</h3>
            <button type="button" onClick={closeForm} style={{ background: 'transparent', border: 'none', fontSize: '18px', cursor: 'pointer', fontWeight: 'bold' }}>✕</button>
          </div>

          <Section title="1. Umum">
            <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
              <Field label="Nama Template">
                <input type="text" value={tpl.name} onChange={(e) => upd({ name: e.target.value })} required style={inputStyle} />
              </Field>
              <Field label="Judul Dokumen">
                <input type="text" value={tpl.title} onChange={(e) => upd({ title: e.target.value })} placeholder={K.title} style={inputStyle} />
              </Field>
              <Field label="Ukuran Kertas" basis="23%">
                <select value={tpl.paper} onChange={(e) => upd({ paper: e.target.value })} style={inputStyle}>
                  <option value="A4">A4</option>
                  <option value="Letter">Letter</option>
                </select>
              </Field>
              <Field label="Orientasi" basis="23%">
                <select value={tpl.orientation} onChange={(e) => upd({ orientation: e.target.value })} style={inputStyle}>
                  <option value="portrait">Portrait</option>
                  <option value="landscape">Landscape</option>
                </select>
              </Field>
              <Field label="Warna Aksen" basis="23%">
                <input type="color" value={tpl.accentColor} onChange={(e) => upd({ accentColor: e.target.value })} style={{ ...inputStyle, padding: '2px', height: '34px' }} />
              </Field>
              <Field label="Simbol Mata Uang" basis="23%">
                <input type="text" value={tpl.currencyPrefix} onChange={(e) => upd({ currencyPrefix: e.target.value })} placeholder="Rp" maxLength={10} style={inputStyle} />
              </Field>
              <Field label="Teks Footer (setiap halaman)" basis="100%">
                <input type="text" value={tpl.footer} onChange={(e) => upd({ footer: e.target.value })} style={inputStyle} />
              </Field>
              <div style={{ flexBasis: '100%' }}>
                <Check checked={tpl.isDefault} onChange={(v) => upd({ isDefault: v })}>Jadikan template default</Check>
              </div>
            </div>
          </Section>

          <Section title="2. Kop Perusahaan" right={<Check checked={tpl.company.show} onChange={(v) => updSub('company', { show: v })}>Tampilkan</Check>}>
            {tpl.company.show && (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                <Field label="Nama Perusahaan" basis="100%">
                  <input type="text" value={tpl.company.name} onChange={(e) => updSub('company', { name: e.target.value })} style={inputStyle} />
                </Field>
                <Field label="Alamat" basis="100%">
                  <input type="text" value={tpl.company.address} onChange={(e) => updSub('company', { address: e.target.value })} style={inputStyle} />
                </Field>
                <Field label="Telepon">
                  <input type="text" value={tpl.company.phone} onChange={(e) => updSub('company', { phone: e.target.value })} style={inputStyle} />
                </Field>
                <Field label="Email">
                  <input type="text" value={tpl.company.email} onChange={(e) => updSub('company', { email: e.target.value })} style={inputStyle} />
                </Field>
              </div>
            )}
          </Section>

          <Section title="3. Info Dokumen (blok kanan atas)">
            {tpl.meta.map((m, i) => (
              <div key={m.key} style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '6px' }}>
                <Check checked={m.show} onChange={(v) => updList('meta', i, { show: v })}>Tampil</Check>
                <input type="text" value={m.label} onChange={(e) => updList('meta', i, { label: e.target.value })} style={{ ...inputStyle, width: '240px' }} />
                <button type="button" style={smallBtn} onClick={() => moveItem('meta', i, -1)} disabled={i === 0}>↑</button>
                <button type="button" style={smallBtn} onClick={() => moveItem('meta', i, 1)} disabled={i === tpl.meta.length - 1}>↓</button>
              </div>
            ))}
          </Section>

          <Section
            title={`4. Blok ${partyWord}`}
            right={<Check checked={tpl.supplier.show} onChange={(v) => updSub('supplier', { show: v })}>Tampilkan</Check>}
          >
            {tpl.supplier.show && (
              <Field label="Judul Blok" basis="100%">
                <input type="text" value={tpl.supplier.label} onChange={(e) => updSub('supplier', { label: e.target.value })} style={{ ...inputStyle, width: '300px' }} />
              </Field>
            )}
          </Section>

          <Section title="5. Kolom Tabel Produk (urutan = urutan di PDF)">
            {tpl.columns.map((c, i) => (
              <div key={c.key} style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '6px' }}>
                <Check checked={c.show} onChange={(v) => updList('columns', i, { show: v })}>Tampil</Check>
                <input type="text" value={c.label} onChange={(e) => updList('columns', i, { label: e.target.value })} style={{ ...inputStyle, width: '240px' }} />
                <button type="button" style={smallBtn} onClick={() => moveItem('columns', i, -1)} disabled={i === 0}>↑</button>
                <button type="button" style={smallBtn} onClick={() => moveItem('columns', i, 1)} disabled={i === tpl.columns.length - 1}>↓</button>
              </div>
            ))}
          </Section>

          <Section title="6. Ringkasan Total">
            <div style={{ display: 'flex', gap: '20px', flexWrap: 'wrap' }}>
              <Check checked={tpl.totals.showSubtotal} onChange={(v) => updSub('totals', { showSubtotal: v })}>Subtotal</Check>
              <Check checked={tpl.totals.showTax} onChange={(v) => updSub('totals', { showTax: v })}>Pajak (tampil bila &gt; 0)</Check>
              <Check checked={tpl.totals.showTotal} onChange={(v) => updSub('totals', { showTotal: v })}>Total</Check>
            </div>
          </Section>

          <Section title={`7. Catatan ${K.short}`} right={<Check checked={tpl.notes.show} onChange={(v) => updSub('notes', { show: v })}>Tampilkan</Check>}>
            {tpl.notes.show && (
              <Field label="Judul Bagian" basis="100%">
                <input type="text" value={tpl.notes.label} onChange={(e) => updSub('notes', { label: e.target.value })} style={{ ...inputStyle, width: '300px' }} />
              </Field>
            )}
            <div style={{ fontSize: '12px', color: '#777', marginTop: '6px' }}>Isi catatan diambil dari kolom “Catatan” pada tiap {K.short}.</div>
          </Section>

          <Section title="8. Syarat & Ketentuan" right={<Check checked={tpl.terms.show} onChange={(v) => updSub('terms', { show: v })}>Tampilkan</Check>}>
            {tpl.terms.show && (
              <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px' }}>
                <Field label="Judul Bagian" basis="100%">
                  <input type="text" value={tpl.terms.label} onChange={(e) => updSub('terms', { label: e.target.value })} style={{ ...inputStyle, width: '300px' }} />
                </Field>
                <Field label="Isi (tiap baris = satu poin)" basis="100%">
                  <textarea value={tpl.terms.text} onChange={(e) => updSub('terms', { text: e.target.value })} rows={5} style={{ ...inputStyle, fontFamily: 'inherit' }} />
                </Field>
              </div>
            )}
          </Section>

          <Section title="9. Tanda Tangan (maks. 4)" right={<Check checked={tpl.signatures.show} onChange={(v) => updSub('signatures', { show: v })}>Tampilkan</Check>}>
            {tpl.signatures.show && (
              <>
                <div style={{ fontSize: '12px', color: '#777', marginBottom: '8px' }}>
                  Nama terang dicetak di bawah garis tanda tangan. Isi <code>{'{pembuat}'}</code> untuk otomatis memakai email pembuat dokumen, atau kosongkan agar tidak dicetak.
                </div>
                {tpl.signatures.labels.map((l, i) => (
                  <div key={i} style={{ display: 'flex', gap: '8px', marginBottom: '6px', flexWrap: 'wrap' }}>
                    <input type="text" value={l} placeholder="Label (mis. Disetujui oleh)" onChange={(e) => setSigLabel(i, e.target.value)} style={{ ...inputStyle, width: '210px' }} />
                    <input type="text" value={tpl.signatures.names[i] || ''} placeholder="Nama terang (mis. Budi Santoso)" onChange={(e) => setSigName(i, e.target.value)} style={{ ...inputStyle, width: '280px' }} />
                    <button type="button" style={{ ...smallBtn, color: '#d32f2f' }} onClick={() => removeSig(i)}>
                      Hapus
                    </button>
                  </div>
                ))}
                {tpl.signatures.labels.length < 4 && (
                  <button type="button" style={smallBtn} onClick={addSig}>
                    + Tambah kolom tanda tangan
                  </button>
                )}
              </>
            )}
          </Section>

          <div style={{ display: 'flex', gap: '10px' }}>
            <button
              type="submit"
              disabled={saving}
              style={{ background: editingId ? '#ffc107' : '#007bff', color: editingId ? '#000' : 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', fontWeight: 'bold', borderRadius: '4px' }}
            >
              {saving ? 'Menyimpan...' : editingId ? 'Update Template' : 'Simpan Template'}
            </button>
            <button
              type="button"
              onClick={() => setPreview(mergeTemplate(tpl, kind))}
              style={{ background: '#17a2b8', color: 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', borderRadius: '4px' }}
            >
              👁 Pratinjau (data contoh)
            </button>
            <button type="button" onClick={closeForm} style={{ background: '#6c757d', color: 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', borderRadius: '4px' }}>
              Batal
            </button>
          </div>
        </form>
      )}

      <h3 style={{ marginTop: '25px' }}>Daftar Template</h3>
      <table border="1" cellPadding="10" style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ background: '#eee' }}>
            <th>Nama</th>
            <th>Kertas</th>
            <th>Kolom Tampil</th>
            <th>Status</th>
            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {loading ? (
            <tr><td colSpan={5} style={{ textAlign: 'center' }}>Memuat...</td></tr>
          ) : templates.length === 0 ? (
            <tr>
              <td colSpan={5} style={{ textAlign: 'center' }}>
                Belum ada template. PDF memakai template standar bawaan sampai Anda membuat template.
              </td>
            </tr>
          ) : (
            templates.map((t) => (
              <tr key={t.id}>
                <td><b>{t.name}</b></td>
                <td style={{ textAlign: 'center' }}>{t.paper} · {t.orientation === 'landscape' ? 'Landscape' : 'Portrait'}</td>
                <td>{(t.columns || []).filter((c) => c.show).map((c) => c.label).join(', ')}</td>
                <td style={{ textAlign: 'center' }}>
                  {t.isDefault ? <span style={{ background: '#28a745', color: '#fff', padding: '2px 8px', borderRadius: '10px', fontSize: '12px' }}>Default</span> : '-'}
                </td>
                <td>
                  <button onClick={() => setPreview(mergeTemplate(t, kind))} style={{ background: '#17a2b8', color: 'white', border: 'none', padding: '5px 8px', cursor: 'pointer', marginRight: '5px' }}>👁 Pratinjau</button>
                  <button onClick={() => openEdit(t)} style={{ background: '#ffc107', border: 'none', padding: '5px 8px', cursor: 'pointer', marginRight: '5px' }}>Edit</button>
                  {!t.isDefault && (
                    <button onClick={() => handleSetDefault(t)} style={{ background: '#28a745', color: 'white', border: 'none', padding: '5px 8px', cursor: 'pointer', marginRight: '5px' }}>Jadikan Default</button>
                  )}
                  <button onClick={() => handleDelete(t)} style={{ background: '#dc3545', color: 'white', border: 'none', padding: '5px 8px', cursor: 'pointer' }}>Hapus</button>
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>

      {preview && <PdfPreviewModal po={PREVIEWS[kind]} kind={kind} template={preview} onClose={() => setPreview(null)} />}
    </div>
  );
}
