import React, { useState, useEffect } from 'react';
import { TabBar } from '../../components/hrShared';
import {
  useData, Notice, Modal, FormField, Grid, KV, ApprovalPanel, HistoryTable, inputStyle, cell, headCell, tableStyle, fmtDate, rupiah,
} from '../procurement/procShared';
import { FilterBar, matches } from '../sales/salesShared';
import { Kpi, CrmBadge, api, btn, pctTxt, askNote, todayStr, addDaysStr } from './crmShared';

const CH = { email: 'Email', whatsapp: 'WhatsApp', sms: 'SMS', social: 'Media sosial', event: 'Event', ads: 'Iklan', call: 'Telepon', other: 'Lainnya' };
const STATUS = [['draft', 'Draft'], ['pending_approval', 'Menunggu approval'], ['approved', 'Disetujui'], ['running', 'Berjalan'], ['completed', 'Selesai'], ['rejected', 'Ditolak'], ['revision', 'Perlu revisi'], ['cancelled', 'Dibatalkan']];
const blank = () => ({
  name: '', objective: '', content: '', startDate: addDaysStr(todayStr(), 7), endDate: addDaysStr(todayStr(), 37), ownerName: '', notes: '', targetLeads: 0, targetRevenue: 0, budget: 0, channels: ['email'],
  segment: { region: '', segment: '', inactiveDays: 0, minRevenue12m: 0, includeCustomers: true, includeLeads: false },
});

// 8.5 Campaign Management
export default function CampaignModule({ role }) {
  const [tab, setTab] = useState('list');
  const [msg, setMsg] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const bad = (text) => setMsg({ type: 'err', text });
  return (
    <div data-testid="campaign-module">
      <h2 style={{ marginTop: 0 }}>📣 Campaign Management</h2>
      <p style={{ color: '#666', marginTop: 0 }}>Rencanakan kampanye untuk segmen yang tepat, setujui, jalankan, catat respons, dan ukur efektivitasnya (respons, lead, peluang, penjualan, ROI).</p>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <TabBar tabs={[['list', 'Kampanye'], ['report', 'Efektivitas']]} value={tab} onChange={setTab} />
      {tab === 'list' ? <List role={role} ok={ok} bad={bad} /> : <Effect bad={bad} />}
    </div>
  );
}

function List({ role, ok, bad }) {
  const { data: list, reload, loading } = useData('/crm/campaigns');
  const [q, setQ] = useState('');
  const [st, setSt] = useState('');
  const [form, setForm] = useState(null);
  const [detail, setDetail] = useState(null);
  const [targets, setTargets] = useState([]);
  const [resp, setResp] = useState(null);
  const [busy, setBusy] = useState(false);
  const rows = list.filter((c) => (!st || c.status === st) && matches(c, q, ['campaignNumber', 'name', 'ownerName']));
  const cur = detail && (list.find((c) => c.id === detail.id) || detail);

  const loadTargets = async (c) => { try { setTargets(await api.get(`/crm/campaigns/${c.id}/targets`)); } catch { setTargets([]); } };
  useEffect(() => { if (detail) loadTargets(detail); }, [detail?.id]); // eslint-disable-line react-hooks/exhaustive-deps

  const open = (c) => setForm(c ? { ...blank(), ...c, segment: { ...blank().segment, ...(c.segment || {}) }, channels: c.channels || [] } : blank());
  const save = async () => {
    setBusy(true);
    const body = { ...form, targetLeads: Number(form.targetLeads || 0), targetRevenue: Number(form.targetRevenue || 0), budget: Number(form.budget || 0), segment: { ...form.segment, inactiveDays: Number(form.segment.inactiveDays || 0), minRevenue12m: Number(form.segment.minRevenue12m || 0) } };
    try { if (form.id) await api.put(`/crm/campaigns/${form.id}`, body); else await api.post('/crm/campaigns', body); setForm(null); ok('Kampanye disimpan.'); await reload(); } catch (e) { bad(e.message); } finally { setBusy(false); }
  };
  const post = async (c, path, body, text) => { setBusy(true); try { await api.post(`/crm/campaigns/${c.id}/${path}`, body || {}); ok(text); await reload(); await loadTargets(c); } catch (e) { bad(e.message); } finally { setBusy(false); } };
  const del = async (c) => { if (!window.confirm(`Hapus ${c.campaignNumber}?`)) return; try { await api.del(`/crm/campaigns/${c.id}`); ok('Kampanye dihapus.'); setDetail(null); await reload(); } catch (e) { bad(e.message); } };
  const respond = async (c, t, status) => { const note = status === 'opted_out' ? askNote('Alasan menolak (opsional):', false) : ''; if (note === null) return; try { await api.post(`/crm/campaigns/${c.id}/targets/${t.id}/respond`, { status, note }); await loadTargets(c); } catch (e) { bad(e.message); } };
  const setSeg = (p) => setForm({ ...form, segment: { ...form.segment, ...p } });
  const toggleCh = (k) => setForm({ ...form, channels: form.channels.includes(k) ? form.channels.filter((x) => x !== k) : [...form.channels, k] });
  const editable = (c) => ['draft', 'revision', 'rejected'].includes(c.status);
  const running = (c) => ['running', 'completed'].includes(c.status);
  const counts = targets.reduce((a, t) => ({ ...a, [t.status]: (a[t.status] || 0) + 1 }), {});

  return (
    <div>
      <button onClick={() => open(null)} style={btn('#28a745')} data-testid="add-campaign">+ Kampanye baru</button>
      <FilterBar q={q} setQ={setQ} status={st} setStatus={setSt} statuses={STATUS} placeholder="Cari no. / nama kampanye / PIC…" />
      {loading ? <p>Memuat…</p> : (
        <div style={{ overflowX: 'auto' }}>
          <table style={tableStyle}>
            <thead><tr><th style={headCell}>No.</th><th style={headCell}>Kampanye</th><th style={headCell}>Jadwal</th><th style={headCell}>Anggaran</th><th style={headCell}>Target</th><th style={headCell}>PIC</th><th style={headCell}>Status</th><th style={headCell} /></tr></thead>
            <tbody>
              {rows.map((c) => (
                <tr key={c.id} data-testid={`cp-row-${c.campaignNumber}`}>
                  <td style={cell}><b>{c.campaignNumber}</b></td><td style={cell}>{c.name}<div style={{ fontSize: '11px', color: '#777' }}>{(c.channels || []).map((k) => CH[k]).join(', ')}</div></td>
                  <td style={cell}>{fmtDate(c.startDate)} – {fmtDate(c.endDate)}</td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(c.budget)}</td><td style={cell}>{c.targetCount || 0} sasaran</td><td style={cell}>{c.ownerName}</td>
                  <td style={cell}><CrmBadge status={c.status} /></td><td style={cell}><button onClick={() => setDetail(c)} style={btn('#17a2b8')} data-testid={`cp-open-${c.campaignNumber}`}>Buka</button></td>
                </tr>
              ))}
              {rows.length === 0 && <tr><td style={cell} colSpan={8}>Belum ada kampanye.</td></tr>}
            </tbody>
          </table>
        </div>
      )}

      {form && (
        <Modal title={form.id ? `Ubah ${form.campaignNumber}` : 'Kampanye baru'} onClose={() => setForm(null)} width={1000}>
          <Grid>
            <FormField label="Nama kampanye *" basis="45%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="cp-name" /></FormField>
            <FormField label="Penanggung jawab *" basis="25%"><input value={form.ownerName} onChange={(e) => setForm({ ...form, ownerName: e.target.value })} style={inputStyle} data-testid="cp-owner" /></FormField>
            <FormField label="Tujuan & target *" basis="100%"><input value={form.objective} onChange={(e) => setForm({ ...form, objective: e.target.value })} style={inputStyle} data-testid="cp-objective" /></FormField>
            <FormField label="Mulai" basis="16%"><input type="date" value={form.startDate} onChange={(e) => setForm({ ...form, startDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Selesai" basis="16%"><input type="date" value={form.endDate} onChange={(e) => setForm({ ...form, endDate: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Anggaran (Rp)" basis="20%"><input type="number" min="0" value={form.budget} onChange={(e) => setForm({ ...form, budget: e.target.value })} style={inputStyle} data-testid="cp-budget" /></FormField>
            <FormField label="Target lead" basis="14%"><input type="number" min="0" value={form.targetLeads} onChange={(e) => setForm({ ...form, targetLeads: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Target pendapatan (Rp)" basis="22%"><input type="number" min="0" value={form.targetRevenue} onChange={(e) => setForm({ ...form, targetRevenue: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <div style={{ margin: '8px 0' }}><b>Kanal pemasaran *</b> {Object.entries(CH).map(([k, v]) => <label key={k} style={{ marginRight: '12px' }}><input type="checkbox" checked={form.channels.includes(k)} onChange={() => toggleCh(k)} data-testid={`cp-ch-${k}`} /> {v}</label>)}</div>
          <h4 style={{ margin: '8px 0' }}>Segmen sasaran</h4>
          <Grid>
            <FormField label="Wilayah" basis="20%"><input value={form.segment.region} onChange={(e) => setSeg({ region: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Segmen" basis="20%"><input value={form.segment.segment} onChange={(e) => setSeg({ segment: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Tidak membeli > (hari)" basis="18%"><input type="number" min="0" value={form.segment.inactiveDays} onChange={(e) => setSeg({ inactiveDays: e.target.value })} style={inputStyle} data-testid="cp-inactive" /></FormField>
            <FormField label="Nilai beli 12 bln ≥ (Rp)" basis="20%"><input type="number" min="0" value={form.segment.minRevenue12m} onChange={(e) => setSeg({ minRevenue12m: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <label style={{ marginRight: '16px' }}><input type="checkbox" checked={form.segment.includeCustomers} onChange={(e) => setSeg({ includeCustomers: e.target.checked })} data-testid="cp-incl-cust" /> Customer aktif</label>
          <label><input type="checkbox" checked={form.segment.includeLeads} onChange={(e) => setSeg({ includeLeads: e.target.checked })} data-testid="cp-incl-lead" /> Lead terbuka</label>
          <FormField label="Konten / pesan" basis="100%"><textarea value={form.content} onChange={(e) => setForm({ ...form, content: e.target.value })} style={{ ...inputStyle, minHeight: '56px' }} /></FormField>
          <div style={{ marginTop: '12px' }}><button disabled={busy} onClick={save} style={btn('#28a745')} data-testid="save-campaign">Simpan</button><button onClick={() => setForm(null)} style={btn('#6c757d')}>Batal</button></div>
        </Modal>
      )}

      {cur && (
        <Modal title={`${cur.campaignNumber} — ${cur.name}`} onClose={() => setDetail(null)} width={1000}>
          <Grid>
            <KV label="Status"><CrmBadge status={cur.status} /></KV><KV label="PIC">{cur.ownerName}</KV><KV label="Jadwal">{fmtDate(cur.startDate)} – {fmtDate(cur.endDate)}</KV>
            <KV label="Anggaran">{rupiah(cur.budget)}</KV><KV label="Biaya aktual">{cur.actualCost ? rupiah(cur.actualCost) : '-'}</KV><KV label="Target">{cur.targetLeads} lead · {rupiah(cur.targetRevenue)}</KV>
            <KV label="Kanal">{(cur.channels || []).map((k) => CH[k]).join(', ')}</KV>
            <KV label="Segmen">{[cur.segment?.region && `wilayah ${cur.segment.region}`, cur.segment?.segment && `segmen ${cur.segment.segment}`, cur.segment?.inactiveDays > 0 && `tidak membeli > ${cur.segment.inactiveDays} hari`, cur.segment?.minRevenue12m > 0 && `nilai 12 bln ≥ ${rupiah(cur.segment.minRevenue12m)}`, cur.segment?.includeCustomers && 'customer', cur.segment?.includeLeads && 'lead'].filter(Boolean).join(' · ') || '-'}</KV>
          </Grid>
          <p style={{ fontSize: '13px' }}><b>Tujuan:</b> {cur.objective}{cur.content ? <><br /><b>Konten:</b> {cur.content}</> : null}</p>
          <ApprovalPanel type="campaign" doc={cur} role={role} onDone={async (m) => { ok(m); await reload(); }} onError={bad} />
          <div style={{ margin: '10px 0' }}>
            {editable(cur) && <button onClick={() => open(cur)} style={btn('#ffc107', '#000')}>Ubah</button>}
            {(editable(cur) || cur.status === 'approved') && <button disabled={busy} onClick={() => post(cur, 'targets/generate', {}, 'Daftar target dibentuk dari segmen.')} style={btn('#17a2b8')} data-testid="cp-generate">Bentuk daftar target</button>}
            {editable(cur) && <button disabled={busy} onClick={() => post(cur, 'submit', {}, 'Kampanye diajukan untuk persetujuan.')} style={btn('#28a745')} data-testid="cp-submit">Ajukan</button>}
            {cur.status === 'approved' && <button disabled={busy} onClick={() => post(cur, 'start', {}, 'Kampanye dijalankan.')} style={btn('#28a745')} data-testid="cp-start">Jalankan</button>}
            {cur.status === 'running' && <button disabled={busy} onClick={() => post(cur, 'complete', {}, 'Kampanye selesai.')} style={btn('#6f42c1')} data-testid="cp-complete">Selesaikan</button>}
            {running(cur) && <button onClick={() => { const v = window.prompt('Biaya aktual (Rp):', cur.actualCost || ''); if (v !== null && v !== '') post(cur, 'cost', { actualCost: Number(v) }, 'Biaya aktual dicatat.'); }} style={btn('#fd7e14')}>Catat biaya</button>}
            {running(cur) && <button onClick={() => setResp({ c: cur, name: '', company: '', phone: '', email: '', need: '' })} style={btn('#17a2b8')} data-testid="cp-new-response">+ Respons baru (jadi lead)</button>}
            {['draft', 'revision', 'rejected', 'pending_approval', 'approved', 'running'].includes(cur.status) && <button onClick={() => { const n = askNote('Alasan pembatalan (wajib):'); if (n) post(cur, 'cancel', { note: n }, 'Kampanye dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>}
            {['draft', 'cancelled'].includes(cur.status) && <button onClick={() => del(cur)} style={btn('#dc3545')}>Hapus</button>}
          </div>
          <h4>Daftar target ({targets.length}) — {Object.entries(counts).map(([k, v]) => `${k}: ${v}`).join(' · ')}</h4>
          <div style={{ maxHeight: '260px', overflow: 'auto' }}>
            <table style={tableStyle} data-testid="target-table">
              <thead><tr><th style={headCell}>Sasaran</th><th style={headCell}>Jenis</th><th style={headCell}>Kontak</th><th style={headCell}>Status</th><th style={headCell}>{running(cur) ? 'Catat respons' : ''}</th></tr></thead>
              <tbody>
                {targets.map((t) => (
                  <tr key={t.id}><td style={cell}>{t.name}</td><td style={cell}>{{ customer: 'Customer', lead: 'Lead', new: 'Respons baru' }[t.kind]}</td><td style={cell}>{t.contact}</td><td style={cell}><CrmBadge status={t.status} /></td>
                    <td style={cell}>{running(cur) && t.kind !== 'new' && ['contacted', 'responded', 'converted', 'opted_out'].map((s) => <button key={s} onClick={() => respond(cur, t, s)} style={{ ...btn(s === 'converted' ? '#28a745' : s === 'opted_out' ? '#dc3545' : '#17a2b8'), padding: '3px 8px', fontSize: '11px' }} data-testid={`resp-${s}-${t.name}`}>{{ contacted: 'Dihubungi', responded: 'Merespons', converted: 'Konversi', opted_out: 'Menolak' }[s]}</button>)}</td></tr>
                ))}
                {targets.length === 0 && <tr><td style={cell} colSpan={5}>Belum ada target — bentuk dari segmen.</td></tr>}
              </tbody>
            </table>
          </div>
          <HistoryTable history={cur.history} />
        </Modal>
      )}

      {resp && (
        <Modal title={`Respons baru — ${resp.c.campaignNumber}`} onClose={() => setResp(null)} width={600}>
          <Grid>
            <FormField label="Nama *" basis="45%"><input value={resp.name} onChange={(e) => setResp({ ...resp, name: e.target.value })} style={inputStyle} data-testid="rs-name" /></FormField>
            <FormField label="Perusahaan" basis="45%"><input value={resp.company} onChange={(e) => setResp({ ...resp, company: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Telepon" basis="45%"><input value={resp.phone} onChange={(e) => setResp({ ...resp, phone: e.target.value })} style={inputStyle} data-testid="rs-phone" /></FormField>
            <FormField label="Email" basis="45%"><input value={resp.email} onChange={(e) => setResp({ ...resp, email: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Kebutuhan" basis="100%"><input value={resp.need} onChange={(e) => setResp({ ...resp, need: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button disabled={busy || !resp.name.trim()} data-testid="confirm-response" style={btn('#28a745')} onClick={async () => { setBusy(true); try { const l = await api.post(`/crm/campaigns/${resp.c.id}/responses`, { name: resp.name, company: resp.company, phone: resp.phone, email: resp.email, need: resp.need }); ok(`Lead ${l.leadNumber} dibuat dan diteruskan ke sales (${l.ownerName}).`); setResp(null); await loadTargets(resp.c); } catch (e) { bad(e.message); } finally { setBusy(false); } }}>Simpan sebagai lead</button>
        </Modal>
      )}
    </div>
  );
}

function Effect({ bad }) {
  const [rows, setRows] = useState(null);
  useEffect(() => { api.get('/crm/campaigns/report').then(setRows).catch((e) => bad(e.message)); }, []); // eslint-disable-line react-hooks/exhaustive-deps
  if (!rows) return <p>Memuat…</p>;
  const tot = rows.reduce((a, r) => ({ cost: a.cost + r.cost, leads: a.leads + r.leads, won: a.won + r.wonValue }), { cost: 0, leads: 0, won: 0 });
  return (
    <div>
      <div style={{ display: 'flex', gap: '10px', flexWrap: 'wrap', margin: '8px 0 12px' }}>
        <Kpi testid="ef-cost" label="Total biaya" value={rupiah(tot.cost)} /><Kpi testid="ef-leads" label="Lead dihasilkan" value={tot.leads} /><Kpi testid="ef-won" label="Penjualan dari peluang won" value={rupiah(tot.won)} />
      </div>
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle} data-testid="effect-table">
          <thead><tr><th style={headCell}>Kampanye</th><th style={headCell}>Biaya</th><th style={headCell}>Target</th><th style={headCell}>Dihubungi</th><th style={headCell}>Respons</th><th style={headCell}>Lead</th><th style={headCell}>Biaya/lead</th><th style={headCell}>Peluang</th><th style={headCell}>Won</th><th style={headCell}>ROI</th><th style={headCell}>Capaian lead</th></tr></thead>
          <tbody>
            {rows.map((r) => (
              <tr key={r.id}><td style={cell}><b>{r.campaignNumber}</b> {r.name}<div><CrmBadge status={r.status} /></div></td><td style={{ ...cell, textAlign: 'right' }}>{rupiah(r.cost)}{r.actualCost ? '' : <div style={{ fontSize: '10px', color: '#777' }}>(anggaran)</div>}</td>
                <td style={cell}>{r.targets}</td><td style={cell}>{r.reached} ({pctTxt(r.contactRate)})</td><td style={cell}>{r.responded} ({pctTxt(r.responseRate)})</td><td style={cell}>{r.leads}<div style={{ fontSize: '11px' }}>{r.qualifiedLeads} qualified</div></td>
                <td style={{ ...cell, textAlign: 'right' }}>{r.costPerLead ? rupiah(r.costPerLead) : '-'}</td><td style={cell}>{r.opportunities}</td><td style={{ ...cell, textAlign: 'right' }}>{r.won} · {rupiah(r.wonValue)}</td>
                <td style={{ ...cell, color: r.roiPct < 0 ? '#a71d2a' : '#155724' }}>{pctTxt(r.roiPct)}</td><td style={cell}>{r.targetLeads ? pctTxt(r.leadAchievementPct) : '-'}</td></tr>
            ))}
            {rows.length === 0 && <tr><td style={cell} colSpan={11}>Belum ada kampanye yang disetujui/berjalan.</td></tr>}
          </tbody>
        </table>
      </div>
      <p style={{ fontSize: '12px', color: '#777' }}>ROI = (nilai peluang won dari lead/peluang bertaut kampanye − biaya) ÷ biaya. Biaya memakai biaya aktual bila sudah dicatat, selain itu anggaran.</p>
    </div>
  );
}
