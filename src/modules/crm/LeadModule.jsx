import React, { useState } from 'react';
import {
  useData, Notice, Modal, FormField, Grid, KV, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, rupiah,
} from '../procurement/procShared';
import { FilterBar, matches } from '../sales/salesShared';
import { CrmBadge, SOURCE, api, btn, askNote, todayStr, addDaysStr } from './crmShared';

const STATUS = [['new', 'Baru'], ['contacted', 'Dihubungi'], ['qualified', 'Qualified'], ['unqualified', 'Tidak qualified'], ['nurturing', 'Ditunda'], ['converted', 'Jadi peluang'], ['closed', 'Ditutup']];
const blank = () => ({ name: '', company: '', phone: '', email: '', source: 'website', campaignId: '', referredBy: '', need: '', region: '', ownerName: '', estimatedValue: 0, nextFollowUp: '', followUpNote: '' });

// 8.1 Lead & Prospect Management
export default function LeadModule({ me }) {
  const { data: leads, reload, loading } = useData('/crm/leads');
  const { data: campaigns } = useData('/crm/campaigns');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [src, setSrc] = useState('');
  const [msg, setMsg] = useState(null);
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [qual, setQual] = useState(null);
  const [conv, setConv] = useState(null);
  const [fu, setFu] = useState(null);
  const [busy, setBusy] = useState(false);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  const today = todayStr();
  const rows = leads.filter((l) => (!st || l.status === st) && (!src || l.source === src) && matches(l, q, ['leadNumber', 'name', 'company', 'email', 'phone', 'ownerName']));

  const save = async () => {
    setBusy(true);
    const body = { ...form, estimatedValue: Number(form.estimatedValue || 0) };
    try { if (form.id) await api.put(`/crm/leads/${form.id}`, body); else await api.post('/crm/leads', body); setForm(null); ok('Lead disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const post = async (l, path, body, text, after) => {
    setBusy(true);
    try { const r = await api.post(`/crm/leads/${l.id}/${path}`, body || {}); ok(text); await reload(); after?.(r); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const del = async (l) => { if (!window.confirm(`Hapus ${l.leadNumber}?`)) return; try { await api.del(`/crm/leads/${l.id}`); ok('Lead dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  const closeLead = (l) => { const n = askNote('Alasan menutup lead (wajib):'); if (n) post(l, 'status', { status: 'closed', note: n }, 'Lead ditutup.'); };
  const openEdit = (l) => setForm(l ? { ...blank(), ...l } : blank());
  const editable = (l) => !['converted', 'closed'].includes(l.status);

  const Actions = ({ l }) => (
    <>
      {editable(l) && <button onClick={() => openEdit(l)} style={btn('#ffc107', '#000')}>Ubah</button>}
      {['new', 'nurturing'].includes(l.status) && <button disabled={busy} onClick={() => post(l, 'status', { status: 'contacted', note: '' }, 'Lead ditandai sudah dihubungi.')} style={btn('#17a2b8')} data-testid={`lead-contacted-${l.leadNumber}`}>Sudah dihubungi</button>}
      {editable(l) && <button onClick={() => setQual({ lead: l, budget: false, authority: false, need: false, timeline: false, note: '', result: 'qualified' })} style={btn('#6f42c1')} data-testid={`lead-qualify-${l.leadNumber}`}>Kualifikasi</button>}
      {editable(l) && <button onClick={() => setFu({ lead: l, date: l.nextFollowUp || addDaysStr(today, 3), note: l.followUpNote || '' })} style={btn('#fd7e14')}>Rencana tindak lanjut</button>}
      {l.status === 'qualified' && <button onClick={() => setConv({ lead: l, name: '', value: l.estimatedValue || 0, expectedClose: addDaysStr(today, 30), customerId: '' })} style={btn('#28a745')} data-testid={`lead-convert-${l.leadNumber}`}>Jadikan peluang</button>}
      {editable(l) && <button disabled={busy} onClick={() => closeLead(l)} style={btn('#6c757d')}>Tutup</button>}
      {['new', 'unqualified', 'closed'].includes(l.status) && <button onClick={() => del(l)} style={btn('#dc3545')}>Hapus</button>}
    </>
  );
  const score = (b) => ['budget', 'authority', 'need', 'timeline'].filter((k) => b[k]).length * 25;

  return (
    <div data-testid="lead-module">
      <h2 style={{ marginTop: 0 }}>🎯 Lead & Prospect Management</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Catat calon pelanggan dari berbagai sumber, kualifikasi dengan skor BANT, rencanakan tindak lanjut, lalu konversi lead yang qualified menjadi peluang di Sales Pipeline.</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <button onClick={() => openEdit(null)} style={btn('#28a745')} data-testid="add-lead">+ Lead baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. lead / nama / perusahaan / kontak…" />
      <select value={src} onChange={(e) => setSrc(e.target.value)} style={{ ...inputStyle, width: '200px', marginBottom: '8px' }}><option value="">Semua sumber</option>{Object.entries(SOURCE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select>
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No. lead</th><th style={headCell}>Nama / perusahaan</th><th style={headCell}>Kontak</th><th style={headCell}>Sumber</th><th style={headCell}>Est. nilai</th><th style={headCell}>PIC</th><th style={headCell}>Tindak lanjut</th><th style={headCell}>Status</th><th style={headCell}>Aksi</th></tr></thead>
            <tbody>
              {rows.map((l) => (
                <tr key={l.id} data-testid={`lead-row-${l.leadNumber}`}>
                  <td style={cell}><b>{l.leadNumber}</b></td>
                  <td style={cell}>{l.name}<div style={{ fontSize: '11px', color: '#777' }}>{l.company}</div></td>
                  <td style={cell}>{l.phone}<div style={{ fontSize: '11px', color: '#777' }}>{l.email}</div></td>
                  <td style={cell}>{SOURCE[l.source]}{l.campaignName ? <div style={{ fontSize: '11px' }}>{l.campaignName}</div> : null}</td>
                  <td style={{ ...cell, textAlign: 'right' }}>{rupiah(l.estimatedValue)}</td><td style={cell}>{l.ownerName}</td>
                  <td style={cell}>{l.nextFollowUp ? <span style={{ color: l.nextFollowUp < today && editable(l) ? '#a71d2a' : undefined }}>{fmtDate(l.nextFollowUp)}{l.nextFollowUp < today && editable(l) ? ' (terlambat)' : ''}</span> : '-'}</td>
                  <td style={cell}><CrmBadge status={l.status} />{l.qualification ? <div style={{ fontSize: '11px' }}>skor {l.qualification.score}</div> : null}</td>
                  <td style={cell}><button onClick={() => setDetail(l)} style={btn('#17a2b8')} data-testid={`lead-open-${l.leadNumber}`}>Detail</button><Actions l={l} /></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={9}>Belum ada lead.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? `Ubah ${form.leadNumber}` : 'Lead baru'} onClose={() => setForm(null)}>
          <Grid>
            <FormField label="Nama kontak *" basis="30%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="lead-name" /></FormField>
            <FormField label="Perusahaan" basis="30%"><input value={form.company} onChange={(e) => setForm({ ...form, company: e.target.value })} style={inputStyle} data-testid="lead-company" /></FormField>
            <FormField label="Telepon" basis="22%"><input value={form.phone} onChange={(e) => setForm({ ...form, phone: e.target.value })} style={inputStyle} data-testid="lead-phone" /></FormField>
            <FormField label="Email" basis="30%"><input value={form.email} onChange={(e) => setForm({ ...form, email: e.target.value })} style={inputStyle} data-testid="lead-email" /></FormField>
            <FormField label="Sumber *" basis="22%"><select value={form.source} onChange={(e) => setForm({ ...form, source: e.target.value })} style={inputStyle} data-testid="lead-source">{Object.entries(SOURCE).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            {form.source === 'campaign' && <FormField label="Kampanye" basis="30%"><select value={form.campaignId} onChange={(e) => setForm({ ...form, campaignId: e.target.value })} style={inputStyle}><option value="">— pilih —</option>{campaigns.map((c) => <option key={c.id} value={c.id}>{c.campaignNumber} — {c.name}</option>)}</select></FormField>}
            {form.source === 'referral' && <FormField label="Pemberi referral *" basis="30%"><input value={form.referredBy} onChange={(e) => setForm({ ...form, referredBy: e.target.value })} style={inputStyle} /></FormField>}
            <FormField label="Wilayah" basis="22%"><input value={form.region} onChange={(e) => setForm({ ...form, region: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="PIC sales" basis="22%"><input value={form.ownerName} placeholder={me || 'default: Anda'} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Estimasi nilai (Rp)" basis="22%"><input type="number" min="0" value={form.estimatedValue} onChange={(e) => setForm({ ...form, estimatedValue: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kebutuhan" basis="100%"><textarea value={form.need} onChange={(e) => setForm({ ...form, need: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
            <FormField label="Tindak lanjut berikutnya" basis="22%"><input type="date" value={form.nextFollowUp} onChange={(e) => setForm({ ...form, nextFollowUp: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Rencana tindak lanjut" basis="60%"><input value={form.followUpNote} onChange={(e) => setForm({ ...form, followUpNote: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-lead">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {detail && (() => {
        const l = leads.find((x) => x.id === detail.id) || detail;
        const qa = l.qualification;
        return (
          <Modal title={`${l.leadNumber} — ${l.company || l.name}`} onClose={() => setDetail(null)}>
            <Grid>
              <KV label="Status"><CrmBadge status={l.status} /></KV><KV label="Kontak">{[l.name, l.phone, l.email].filter(Boolean).join(' · ')}</KV><KV label="Sumber">{SOURCE[l.source]}{l.campaignName ? ` — ${l.campaignName}` : ''}{l.referredBy ? ` (${l.referredBy})` : ''}</KV>
              <KV label="PIC">{l.ownerName}</KV><KV label="Wilayah">{l.region}</KV><KV label="Estimasi nilai">{rupiah(l.estimatedValue)}</KV>
              <KV label="Tindak lanjut">{l.nextFollowUp ? `${fmtDate(l.nextFollowUp)} — ${l.followUpNote}` : '-'}</KV><KV label="Peluang">{l.opportunityNumber}</KV>
            </Grid>
            {l.need && <p style={{ fontSize: '13px' }}><b>Kebutuhan:</b> {l.need}</p>}
            {(l.duplicateWarnings || []).length > 0 && <div style={{ background: '#fff3cd', padding: '8px 12px', borderRadius: '4px', fontSize: '13px', marginBottom: '8px' }}>Perhatian: {l.duplicateWarnings.join('; ')}</div>}
            {qa && <div style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '8px 12px', margin: '8px 0', fontSize: '13px' }}><b>Kualifikasi BANT (skor {qa.score}):</b> Budget {qa.budget ? '✔' : '✘'} · Authority {qa.authority ? '✔' : '✘'} · Need {qa.need ? '✔' : '✘'} · Timeline {qa.timeline ? '✔' : '✘'}{qa.note ? ` — ${qa.note}` : ''}</div>}
            <div style={{ margin: '10px 0' }}><Actions l={l} /></div>
            <HistoryTable history={l.history} />
          </Modal>
        );
      })()}

      {qual && (
        <Modal title={`Kualifikasi ${qual.lead.leadNumber}`} onClose={() => setQual(null)} width={560}>
          <p style={{ fontSize: '13px' }}>Centang kriteria yang terpenuhi (masing-masing 25 poin). Skor saat ini: <b data-testid="bant-score">{score(qual)}</b></p>
          {[['budget', 'Budget — pelanggan memiliki anggaran'], ['authority', 'Authority — berbicara dengan pengambil keputusan'], ['need', 'Need — kebutuhan jelas & sesuai produk'], ['timeline', 'Timeline — rencana pembelian dalam waktu dekat']].map(([k, t]) => (
            <label key={k} style={{ display: 'block', margin: '4px 0' }}><input type="checkbox" checked={qual[k]} onChange={(e) => setQual({ ...qual, [k]: e.target.checked })} data-testid={`bant-${k}`} /> {t}</label>
          ))}
          <FormField label="Hasil kualifikasi" basis="100%"><select value={qual.result} onChange={(e) => setQual({ ...qual, result: e.target.value })} style={inputStyle} data-testid="qual-result"><option value="qualified">Qualified (layak dikonversi)</option><option value="nurturing">Ditunda / nurturing</option><option value="unqualified">Tidak qualified</option></select></FormField>
          <FormField label={`Catatan${qual.result === 'qualified' ? '' : ' *'}`} basis="100%"><input value={qual.note} onChange={(e) => setQual({ ...qual, note: e.target.value })} style={inputStyle} data-testid="qual-note" /></FormField>
          <button disabled={busy} style={btn('#28a745')} data-testid="confirm-qualify" onClick={async () => { await post(qual.lead, 'qualify', { budget: qual.budget, authority: qual.authority, need: qual.need, timeline: qual.timeline, note: qual.note, result: qual.result }, 'Hasil kualifikasi disimpan.'); setQual(null); }}>Simpan</button>
        </Modal>
      )}
      {fu && (
        <Modal title={`Tindak lanjut ${fu.lead.leadNumber}`} onClose={() => setFu(null)} width={520}>
          <Grid>
            <FormField label="Tanggal *" basis="35%"><input type="date" value={fu.date} onChange={(e) => setFu({ ...fu, date: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Rencana *" basis="60%"><input value={fu.note} onChange={(e) => setFu({ ...fu, note: e.target.value })} style={inputStyle} data-testid="fu-note" /></FormField>
          </Grid>
          <button disabled={busy} style={btn('#28a745')} data-testid="confirm-fu" onClick={async () => { await post(fu.lead, 'followup', { date: fu.date, note: fu.note }, 'Rencana tindak lanjut disimpan.'); setFu(null); }}>Simpan</button>
        </Modal>
      )}
      {conv && (
        <Modal title={`Konversi ${conv.lead.leadNumber} menjadi peluang`} onClose={() => setConv(null)} width={600}>
          <Grid>
            <FormField label="Nama peluang" basis="100%"><input value={conv.name} placeholder={`Peluang ${conv.lead.company || conv.lead.name}`} onChange={(e) => setConv({ ...conv, name: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Nilai (Rp)" basis="30%"><input type="number" min="0" value={conv.value} onChange={(e) => setConv({ ...conv, value: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Perkiraan penutupan" basis="30%"><input type="date" value={conv.expectedClose} onChange={(e) => setConv({ ...conv, expectedClose: e.target.value })} style={inputStyle} data-testid="conv-close" /></FormField>
          </Grid>
          <button disabled={busy} style={btn('#28a745')} data-testid="confirm-convert" onClick={async () => { await post(conv.lead, 'convert', { name: conv.name, value: Number(conv.value), expectedClose: conv.expectedClose }, 'Lead dikonversi; peluang dibuat di Sales Pipeline.'); setConv(null); setDetail(null); }}>Konversi</button>
        </Modal>
      )}
    </div>
  );
}
