import React, { useState } from 'react';
import { api } from '../../api';
import { TabBar } from '../../components/hrShared';
import {
  useData, PStatus, Notice, Modal, KV, Grid, FormField, ApprovalPanel, HistoryTable, btn, inputStyle, fmtDate, cell, headCell, tableStyle,
  todayISO, normRole, hasMenu,
} from '../procurement/procShared';

const MODES = { road: 'Darat', sea: 'Laut', air: 'Udara', rail: 'Kereta', courier: 'Kurir' };
const blankItem = () => ({ productId: '', name: '', qty: 1, weightKg: '', volumeM3: '' });
const emptyShip = () => ({
  soId: '', customerName: '', originName: '', originAddress: '', originCity: '', destName: '', destAddress: '', destCity: '',
  requiredDate: '', priority: 'normal', notes: '',
});
const emptyPlan = () => ({ name: '', routeName: '', mode: 'road', plannedDepartDate: todayISO(), plannedArrivalDate: '', vehicleId: '', distanceKm: '', notes: '' });
const kg = (v) => `${Number(v || 0).toLocaleString('id-ID')} kg`;

export default function ShipmentPlanningModule({ role, menus }) {
  const [tab, setTab] = useState('ship');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🚚 Shipment & Delivery Planning</h2>
      <p style={{ color: '#666' }}>Terima permintaan pengiriman (dari Sales Order), kelompokkan menurut rute/prioritas/kapasitas, validasi kesiapan barang dan transportasi, lalu ajukan rencana untuk disetujui.</p>
      <TabBar tabs={[['ship', 'Permintaan pengiriman'], ['plan', 'Rencana pengiriman']]} value={tab} onChange={setTab} />
      {tab === 'ship' ? <Shipments menus={menus} /> : <Plans role={normRole(role)} />}
    </div>
  );
}

function Shipments({ menus }) {
  const ships = useData('/shipments');
  const products = useData('/products');
  const sos = useData('/sales-orders', hasMenu(menus, 'sales-orders', 'log-shipments'));
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(emptyShip());
  const [items, setItems] = useState([blankItem()]);
  const [filter, setFilter] = useState('');
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const pickSO = (id) => {
    const so = sos.data.find((x) => x.id === id);
    if (!so) { setForm({ ...form, soId: '' }); return; }
    setForm({ ...form, soId: id, customerName: so.customerName, destAddress: so.customerAddress || '', requiredDate: so.deliveryDate || form.requiredDate });
    setItems((so.items || []).map((it) => ({ productId: it.productId || '', name: it.name, qty: it.qty, weightKg: '', volumeM3: '' })));
  };
  const setItem = (i, patch) => setItems(items.map((x, idx) => (idx === i ? { ...x, ...patch } : x)));
  const pickProduct = (i, pid) => {
    const p = products.data.find((x) => x.id === pid);
    setItem(i, p ? { productId: pid, name: p.name } : { productId: '' });
  };
  const open = (s) => {
    if (s) {
      setEditing(s.id);
      setForm({ soId: s.soId || '', customerName: s.customerName, originName: s.originName || '', originAddress: s.originAddress, originCity: s.originCity, destName: s.destName || '', destAddress: s.destAddress, destCity: s.destCity, requiredDate: s.requiredDate, priority: s.priority, notes: s.notes || '' });
      setItems((s.items || []).map((it) => ({ productId: it.productId || '', name: it.name, qty: it.qty, weightKg: it.weightKg, volumeM3: it.volumeM3 })));
    } else { setEditing(null); setForm(emptyShip()); setItems([blankItem()]); }
    setShow(true); setDetail(null); setMsg(null);
  };
  const save = async () => {
    try {
      const body = { ...form, items: items.map((i) => ({ productId: i.productId, name: i.name, qty: Number(i.qty), weightKg: Number(i.weightKg || 0), volumeM3: Number(i.volumeM3 || 0) })) };
      const saved = editing ? await api.put(`/shipments/${editing}`, body) : await api.post('/shipments', body);
      await ships.reload(); setShow(false); setDetail(saved); ok(`Permintaan pengiriman ${saved.shipmentNumber} tersimpan (tracking ${saved.trackingCode}).`);
    } catch (e) { err(e.message); }
  };
  const act = async (fn, text) => { try { await fn(); await ships.reload(); setDetail(null); ok(text); } catch (e) { err(e.message); } };
  const rows = ships.data.filter((s) => !filter || s.status === filter);

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {ships.error && <Notice msg={{ type: 'err', text: ships.error }} onClose={() => {}} />}
      {!show && (
        <div style={{ display: 'flex', gap: '8px', marginBottom: '10px' }}>
          <button onClick={() => open(null)} style={btn('#28a745')} data-testid="new-shipment">+ Permintaan pengiriman</button>
          <select value={filter} onChange={(e) => setFilter(e.target.value)} style={{ padding: '6px' }}>
            <option value="">Semua status</option>
            {['requested', 'planned', 'approved', 'in_transit', 'delivered', 'failed', 'cancelled'].map((s) => <option key={s} value={s}>{s}</option>)}
          </select>
        </div>
      )}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah permintaan' : 'Permintaan pengiriman baru'}</h3>
          <Grid>
            {sos.data.length > 0 && (
              <FormField label="Dari Sales Order (opsional)" basis="48%">
                <select disabled={!!editing} value={form.soId} onChange={(e) => pickSO(e.target.value)} style={inputStyle} data-testid="ship-so">
                  <option value="">— manual —</option>
                  {sos.data.map((s) => <option key={s.id} value={s.id}>{s.soNumber} — {s.customerName}</option>)}
                </select>
              </FormField>
            )}
            <FormField label="Customer/penerima *"><input value={form.customerName} onChange={(e) => setForm({ ...form, customerName: e.target.value })} style={inputStyle} data-testid="ship-customer" /></FormField>
            <FormField label="Tanggal dibutuhkan *"><input type="date" min={todayISO()} value={form.requiredDate} onChange={(e) => setForm({ ...form, requiredDate: e.target.value })} style={inputStyle} data-testid="ship-date" /></FormField>
            <FormField label="Prioritas"><select value={form.priority} onChange={(e) => setForm({ ...form, priority: e.target.value })} style={inputStyle}><option value="normal">Normal</option><option value="urgent">Urgent</option><option value="express">Express</option></select></FormField>
            <FormField label="Lokasi asal (nama)"><input value={form.originName} onChange={(e) => setForm({ ...form, originName: e.target.value })} style={inputStyle} placeholder="mis. Gudang Pusat" /></FormField>
            <FormField label="Alamat asal *" basis="40%"><input value={form.originAddress} onChange={(e) => setForm({ ...form, originAddress: e.target.value })} style={inputStyle} data-testid="ship-oaddr" /></FormField>
            <FormField label="Kota asal *"><input value={form.originCity} onChange={(e) => setForm({ ...form, originCity: e.target.value })} style={inputStyle} data-testid="ship-ocity" /></FormField>
            <FormField label="Lokasi tujuan (nama)"><input value={form.destName} onChange={(e) => setForm({ ...form, destName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Alamat tujuan *" basis="40%"><input value={form.destAddress} onChange={(e) => setForm({ ...form, destAddress: e.target.value })} style={inputStyle} data-testid="ship-daddr" /></FormField>
            <FormField label="Kota tujuan *"><input value={form.destCity} onChange={(e) => setForm({ ...form, destCity: e.target.value })} style={inputStyle} data-testid="ship-dcity" /></FormField>
          </Grid>
          <table style={tableStyle}>
            <thead><tr>{['Barang', 'Qty', 'Berat/unit (kg)', 'Volume/unit (m³)', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {items.map((it, i) => (
                <tr key={i}>
                  <td style={cell}>
                    <select value={it.productId} onChange={(e) => pickProduct(i, e.target.value)} style={inputStyle}><option value="">— non-katalog —</option>{products.data.map((p) => <option key={p.id} value={p.id}>{p.sku ? `${p.sku} — ` : ''}{p.name}</option>)}</select>
                    {!it.productId && <input placeholder="Nama barang" value={it.name} onChange={(e) => setItem(i, { name: e.target.value })} style={{ ...inputStyle, marginTop: '4px' }} data-testid={`ship-iname-${i}`} />}
                    {it.productId && <div style={{ fontSize: '11px', color: '#777' }}>{it.name}</div>}
                  </td>
                  <td style={cell}><input type="number" min="1" value={it.qty} onChange={(e) => setItem(i, { qty: e.target.value })} style={{ ...inputStyle, width: '80px' }} data-testid={`ship-iqty-${i}`} /></td>
                  <td style={cell}><input type="number" min="0" step="0.01" value={it.weightKg} onChange={(e) => setItem(i, { weightKg: e.target.value })} style={{ ...inputStyle, width: '110px' }} data-testid={`ship-iw-${i}`} /></td>
                  <td style={cell}><input type="number" min="0" step="0.001" value={it.volumeM3} onChange={(e) => setItem(i, { volumeM3: e.target.value })} style={{ ...inputStyle, width: '110px' }} data-testid={`ship-iv-${i}`} /></td>
                  <td style={cell}><button onClick={() => setItems(items.filter((_, x) => x !== i))} style={btn('#dc3545')}>Hapus</button></td>
                </tr>
              ))}
            </tbody>
          </table>
          <button onClick={() => setItems([...items, blankItem()])} style={{ ...btn('#17a2b8'), marginTop: '6px' }}>+ Barang</button>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '10px' }}>
            <button onClick={save} style={btn('#007bff')} data-testid="save-shipment">Simpan</button>
            <button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No.', 'SO', 'Customer', 'Tujuan', 'Dibutuhkan', 'Prioritas', 'Muatan', 'Rencana', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {rows.map((s) => (
              <tr key={s.id} data-testid={`ship-row-${s.shipmentNumber}`}>
                <td style={cell}><b>{s.shipmentNumber}</b></td><td style={cell}>{s.soNumber || '-'}</td><td style={cell}>{s.customerName}</td><td style={cell}>{s.destCity}</td>
                <td style={{ ...cell, color: s.delay?.delayed ? '#a71d2a' : '#333' }}>{fmtDate(s.requiredDate)}{s.delay?.delayed && s.status !== 'delivered' ? ` (+${s.delay.days}h)` : ''}</td>
                <td style={cell}><PStatus status={s.priority} /></td><td style={cell}>{kg(s.totalWeightKg)} · {s.totalVolumeM3} m³</td>
                <td style={cell}>{s.planNumber || '-'}</td><td style={cell}><PStatus status={s.status} /></td>
                <td style={cell}><button onClick={() => setDetail(s)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {rows.length === 0 && <tr><td colSpan={10} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada permintaan pengiriman.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && (
        <Modal title={`Pengiriman ${detail.shipmentNumber}`} onClose={() => setDetail(null)}>
          <Grid>
            <KV label="Status"><PStatus status={detail.status} /></KV><KV label="Kode tracking">{detail.trackingCode}</KV><KV label="Sales Order">{detail.soNumber}</KV>
            <KV label="Customer">{detail.customerName}</KV><KV label="Asal">{detail.originName} {detail.originAddress}, {detail.originCity}</KV>
            <KV label="Tujuan">{detail.destName} {detail.destAddress}, {detail.destCity}</KV><KV label="Dibutuhkan">{fmtDate(detail.requiredDate)}</KV>
            <KV label="Muatan">{kg(detail.totalWeightKg)} · {detail.totalVolumeM3} m³</KV><KV label="Rencana">{detail.planNumber}</KV>
          </Grid>
          <table style={tableStyle}>
            <thead><tr>{['Barang', 'Qty', 'Berat/unit', 'Volume/unit'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>{(detail.items || []).map((it, i) => <tr key={i}><td style={cell}>{it.name}</td><td style={cell}>{it.qty}</td><td style={cell}>{it.weightKg} kg</td><td style={cell}>{it.volumeM3} m³</td></tr>)}</tbody>
          </table>
          {detail.status === 'requested' && (
            <div style={{ margin: '10px 0' }}>
              <button onClick={() => open(detail)} style={btn('#007bff')}>Ubah</button>
              <button onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) act(() => api.post(`/shipments/${detail.id}/cancel`, { note: n }), 'Permintaan dibatalkan.'); }} style={btn('#6c757d')}>Batalkan</button>
              <button onClick={() => { if (window.confirm('Hapus permintaan ini?')) act(() => api.del(`/shipments/${detail.id}`), 'Permintaan dihapus.'); }} style={btn('#dc3545')}>Hapus</button>
            </div>
          )}
          <HistoryTable history={detail.history} />
        </Modal>
      )}
    </div>
  );
}

function Plans({ role }) {
  const plans = useData('/shipment-plans');
  const ships = useData('/shipments');
  const vehicles = useData('/vehicles');
  const [msg, setMsg] = useState(null);
  const [show, setShow] = useState(false);
  const [editing, setEditing] = useState(null);
  const [form, setForm] = useState(emptyPlan());
  const [sel, setSel] = useState([]);
  const [sugg, setSugg] = useState({ by: 'route', capacityKg: '' });
  const [groups, setGroups] = useState(null);
  const [detail, setDetail] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const candidates = ships.data.filter((s) => s.status === 'requested' || (editing && s.planId === editing));
  const chosen = ships.data.filter((s) => sel.includes(s.id));
  const totW = chosen.reduce((a, s) => a + Number(s.totalWeightKg || 0), 0);
  const totV = chosen.reduce((a, s) => a + Number(s.totalVolumeM3 || 0), 0);
  const veh = vehicles.data.find((v) => v.id === form.vehicleId);
  const over = veh && ((veh.capacityKg > 0 && totW > veh.capacityKg) || (veh.capacityM3 > 0 && totV > veh.capacityM3));

  const open = (p) => {
    if (p) {
      setEditing(p.id);
      setForm({ name: p.name, routeName: p.routeName || '', mode: p.mode, plannedDepartDate: p.plannedDepartDate, plannedArrivalDate: p.plannedArrivalDate, vehicleId: p.vehicleId || '', distanceKm: p.distanceKm || '', notes: p.notes || '' });
      setSel(p.shipmentIds || []);
    } else { setEditing(null); setForm(emptyPlan()); setSel([]); }
    setGroups(null); setShow(true); setDetail(null); setMsg(null);
  };
  const loadGroups = async () => {
    try { setGroups(await api.get(`/shipment-plans/suggest?by=${sugg.by}${sugg.by === 'capacity' ? `&capacityKg=${Number(sugg.capacityKg) || 0}` : ''}`)); } catch (e) { err(e.message); }
  };
  const save = async () => {
    try {
      const body = { ...form, distanceKm: Number(form.distanceKm || 0), shipmentIds: sel };
      const saved = editing ? await api.put(`/shipment-plans/${editing}`, body) : await api.post('/shipment-plans', body);
      await Promise.all([plans.reload(), ships.reload()]); setShow(false); setDetail(saved); ok(`Rencana ${saved.planNumber} tersimpan sebagai draft.`);
    } catch (e) { err(e.message); }
  };
  const reload = async (id, text) => {
    await Promise.all([plans.reload(), ships.reload()]);
    try { setDetail(await api.get(`/shipment-plans/${id}`)); } catch { setDetail(null); }
    if (text) ok(text);
  };

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      {!show && <button onClick={() => open(null)} style={{ ...btn('#28a745'), marginBottom: '10px' }} data-testid="new-plan">+ Rencana pengiriman</button>}
      {show && (
        <div style={{ background: '#f9f9f9', padding: '16px', border: '1px solid #ddd', borderRadius: '8px', marginBottom: '16px' }}>
          <h3 style={{ marginTop: 0 }}>{editing ? 'Ubah rencana' : 'Rencana pengiriman baru'}</h3>
          <div style={{ background: '#fff', border: '1px solid #e1e1e1', borderRadius: '6px', padding: '10px', marginBottom: '10px' }}>
            <b>Pengelompokan otomatis</b>{' '}
            <select value={sugg.by} onChange={(e) => setSugg({ ...sugg, by: e.target.value })} style={{ padding: '5px' }} data-testid="sugg-by">
              <option value="route">Berdasarkan rute</option><option value="priority">Berdasarkan prioritas</option><option value="capacity">Berdasarkan kapasitas kendaraan</option>
            </select>{' '}
            {sugg.by === 'capacity' && <input type="number" min="1" placeholder="kapasitas kg" value={sugg.capacityKg} onChange={(e) => setSugg({ ...sugg, capacityKg: e.target.value })} style={{ padding: '5px', width: '110px' }} data-testid="sugg-cap" />}{' '}
            <button onClick={loadGroups} style={btn('#17a2b8')} data-testid="sugg-load">Kelompokkan</button>
            {groups && (
              <div style={{ marginTop: '6px' }}>
                {groups.map((g) => (
                  <div key={g.key} style={{ padding: '4px 0', borderBottom: '1px solid #eee', fontSize: '13px' }}>
                    <b>{g.label}</b> — {g.count} pengiriman, {kg(g.totalWeightKg)}, {g.totalVolumeM3} m³ ({(g.shipmentNumbers || []).join(', ')}){' '}
                    <button onClick={() => { setSel(g.shipmentIds); if (!form.name) setForm({ ...form, name: g.label }); }} style={btn('#28a745')}>Pilih grup</button>
                  </div>
                ))}
                {groups.length === 0 && <i style={{ color: '#888' }}>Tidak ada permintaan yang menunggu dikelompokkan.</i>}
              </div>
            )}
          </div>
          <Grid>
            <FormField label="Nama rencana *" basis="30%"><input value={form.name} onChange={(e) => setForm({ ...form, name: e.target.value })} style={inputStyle} data-testid="plan-name" /></FormField>
            <FormField label="Rute" basis="22%"><input value={form.routeName} onChange={(e) => setForm({ ...form, routeName: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Moda" basis="14%"><select value={form.mode} onChange={(e) => setForm({ ...form, mode: e.target.value })} style={inputStyle} data-testid="plan-mode">{Object.entries(MODES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Berangkat *" basis="15%"><input type="date" min={todayISO()} value={form.plannedDepartDate} onChange={(e) => setForm({ ...form, plannedDepartDate: e.target.value })} style={inputStyle} data-testid="plan-depart" /></FormField>
            <FormField label="Tiba *" basis="15%"><input type="date" value={form.plannedArrivalDate} onChange={(e) => setForm({ ...form, plannedArrivalDate: e.target.value })} style={inputStyle} data-testid="plan-arrive" /></FormField>
            <FormField label="Kendaraan armada (opsional)" basis="30%">
              <select value={form.vehicleId} onChange={(e) => setForm({ ...form, vehicleId: e.target.value })} style={inputStyle} data-testid="plan-vehicle">
                <option value="">— carrier eksternal / belum ditentukan —</option>
                {vehicles.data.filter((v) => v.status !== 'inactive').map((v) => <option key={v.id} value={v.id}>{v.plateNumber} ({v.capacityKg || 0} kg) — {v.status}</option>)}
              </select>
            </FormField>
            <FormField label="Jarak (km)" basis="12%"><input type="number" min="0" value={form.distanceKm} onChange={(e) => setForm({ ...form, distanceKm: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <b>Pengiriman dalam rencana</b>
          <div style={{ maxHeight: '190px', overflowY: 'auto', border: '1px solid #ddd', background: '#fff', margin: '6px 0' }}>
            {candidates.map((s) => (
              <label key={s.id} style={{ display: 'block', padding: '4px 8px', borderBottom: '1px solid #eee', fontSize: '13px' }}>
                <input type="checkbox" checked={sel.includes(s.id)} onChange={() => setSel(sel.includes(s.id) ? sel.filter((x) => x !== s.id) : [...sel, s.id])} data-testid={`pick-ship-${s.shipmentNumber}`} /> <b>{s.shipmentNumber}</b> · {s.customerName} · {s.destCity} · {kg(s.totalWeightKg)} · butuh {fmtDate(s.requiredDate)} · {s.priority}
              </label>
            ))}
            {candidates.length === 0 && <div style={{ padding: '8px', color: '#888' }}>Tidak ada permintaan pengiriman yang tersedia.</div>}
          </div>
          <div style={{ fontSize: '13px', color: over ? '#a71d2a' : '#155724', fontWeight: 'bold' }}>
            Muatan terpilih: {sel.length} pengiriman · {kg(totW)} · {totV.toFixed(2)} m³
            {veh && ` — kapasitas ${veh.plateNumber}: ${veh.capacityKg || 0} kg / ${veh.capacityM3 || 0} m³`}{over ? ' ⚠ MELEBIHI KAPASITAS' : ''}
          </div>
          <FormField label="Catatan" basis="100%"><input value={form.notes} onChange={(e) => setForm({ ...form, notes: e.target.value })} style={inputStyle} /></FormField>
          <div style={{ marginTop: '10px' }}>
            <button onClick={save} style={btn('#007bff')} data-testid="save-plan">Simpan draft</button>
            <button onClick={() => setShow(false)} style={btn('#6c757d')}>Batal</button>
          </div>
        </div>
      )}
      <div style={{ overflowX: 'auto' }}>
        <table style={tableStyle}>
          <thead><tr>{['No. rencana', 'Nama', 'Moda', 'Berangkat', 'Tiba', 'Pengiriman', 'Muatan', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {plans.data.map((p) => (
              <tr key={p.id} data-testid={`plan-row-${p.planNumber}`}>
                <td style={cell}><b>{p.planNumber}</b></td><td style={cell}>{p.name}</td><td style={cell}>{MODES[p.mode]}</td><td style={cell}>{fmtDate(p.plannedDepartDate)}</td><td style={cell}>{fmtDate(p.plannedArrivalDate)}</td>
                <td style={cell}>{p.shipmentCount}</td><td style={cell}>{kg(p.totalWeightKg)}</td><td style={cell}><PStatus status={p.status} /></td>
                <td style={cell}><button onClick={() => reload(p.id)} style={btn('#17a2b8')}>Rincian</button></td>
              </tr>
            ))}
            {plans.data.length === 0 && <tr><td colSpan={9} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada rencana pengiriman.</td></tr>}
          </tbody>
        </table>
      </div>
      {detail && <PlanDetail p={detail} role={role} onClose={() => setDetail(null)} onEdit={() => open(detail)} onChanged={(t) => reload(detail.id, t)} onError={err} onDeleted={async () => { await Promise.all([plans.reload(), ships.reload()]); setDetail(null); ok('Rencana dihapus.'); }} />}
    </div>
  );
}

function PlanDetail({ p, role, onClose, onEdit, onChanged, onError, onDeleted }) {
  const [override, setOverride] = useState('');
  const [busy, setBusy] = useState(false);
  const v = p.validation || {};
  const issues = v.readinessIssues || [];
  const editable = ['draft', 'revision'].includes(p.status);
  const run = async (fn, text) => { setBusy(true); try { await fn(); await onChanged(text); } catch (e) { onError(e.message); } finally { setBusy(false); } };
  return (
    <Modal title={`Rencana ${p.planNumber} — ${p.name}`} onClose={onClose} width={1040}>
      <Grid>
        <KV label="Status"><PStatus status={p.status} /></KV><KV label="Moda">{MODES[p.mode]}</KV><KV label="Rute">{p.routeName || `${p.originCity} → ${(p.destCities || []).join(', ')}`}</KV>
        <KV label="Berangkat">{fmtDate(p.plannedDepartDate)}</KV><KV label="Tiba">{fmtDate(p.plannedArrivalDate)}</KV><KV label="Kendaraan">{p.vehiclePlate || '-'}</KV>
        <KV label="Muatan">{kg(p.totalWeightKg)} · {p.totalVolumeM3} m³</KV><KV label="Jarak">{p.distanceKm ? `${p.distanceKm} km` : '-'}</KV><KV label="Pengiriman">{(p.shipmentNumbers || []).join(', ')}</KV>
      </Grid>
      <div style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '10px', background: '#fafafa', margin: '8px 0' }}>
        <b>Validasi rencana</b>
        <ul style={{ margin: '6px 0 0 18px', fontSize: '13px' }}>
          <li style={{ color: v.overCapacity ? '#a71d2a' : '#155724' }}>{v.overCapacity ? '❌ Muatan melebihi kapasitas kendaraan' : '✅ Kapasitas muatan memadai'}{v.capacityKg ? ` (${v.capacityKg} kg / ${v.capacityM3 || 0} m³)` : ''}</li>
          <li style={{ color: v.transportOk ? '#155724' : '#a71d2a' }}>{v.transportOk ? '✅ Transportasi tersedia' : `❌ ${v.transportNote}`}</li>
          {issues.length === 0 ? <li style={{ color: '#155724' }}>✅ Barang siap (stok mencukupi)</li> : issues.map((x, i) => <li key={i} style={{ color: '#a71d2a' }}>❌ {x}</li>)}
        </ul>
        {p.overrideReason ? <div style={{ fontSize: '12px', marginTop: '4px' }}>Pengecualian kesiapan barang: “{p.overrideReason}”</div> : null}
      </div>
      {editable && (
        <div style={{ background: '#f3f8ff', padding: '10px', borderRadius: '6px', margin: '8px 0' }}>
          {issues.length > 0 && <FormField label="Alasan pengecualian kesiapan barang (wajib bila stok kurang)" basis="100%"><input value={override} onChange={(e) => setOverride(e.target.value)} style={inputStyle} data-testid="override-reason" /></FormField>}
          <button disabled={busy} onClick={() => run(() => api.post(`/shipment-plans/${p.id}/submit`, { overrideReason: override }), 'Rencana diajukan untuk approval.')} style={btn('#28a745')} data-testid="submit-plan">Validasi & ajukan approval</button>
          <button onClick={onEdit} style={btn('#007bff')}>Ubah</button>
          {p.status === 'draft' && <button disabled={busy} onClick={async () => { if (window.confirm('Hapus rencana ini?')) { try { await api.del(`/shipment-plans/${p.id}`); await onDeleted(); } catch (e) { onError(e.message); } } }} style={btn('#dc3545')}>Hapus</button>}
        </div>
      )}
      {['draft', 'revision', 'pending_approval', 'approved'].includes(p.status) && (
        <button disabled={busy} onClick={() => { const n = window.prompt('Alasan pembatalan (wajib):'); if (n && n.trim()) run(() => api.post(`/shipment-plans/${p.id}/cancel`, { note: n }), 'Rencana dibatalkan; pengiriman dikembalikan ke daftar permintaan.'); }} style={btn('#6c757d')}>Batalkan rencana</button>
      )}
      <ApprovalPanel type="shipplan" doc={p} role={role} onDone={onChanged} onError={onError} />
      {p.status === 'approved' && <p style={{ color: '#155724' }}>Rencana disetujui — lanjutkan ke menu <b>Transportation Management</b> untuk membuat transport order.</p>}
      <HistoryTable history={p.history} />
    </Modal>
  );
}
