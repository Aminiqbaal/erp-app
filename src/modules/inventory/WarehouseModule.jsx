import React, { useState, useEffect, useCallback } from 'react';
import { api } from '../../api';
import { TabBar, downloadCsv } from '../../components/hrShared';
import { useData, PStatus, Notice, Modal, KV, Grid, FormField, btn, inputStyle, fmtDate, cell, headCell, tableStyle, normRole } from '../procurement/procShared';
import { useInvRef, parseList, TRACK_LABEL } from './invShared';

const WH_TYPES = { main: 'Gudang utama', branch: 'Cabang', transit: 'Transit', quarantine: 'Karantina', other: 'Lainnya' };

export default function WarehouseModule({ role }) {
  const r = normRole(role);
  const admin = r === 'admin' || r === 'super_admin';
  const [tab, setTab] = useState('master');
  return (
    <div>
      <h2 style={{ marginTop: 0 }}>🏬 Warehouse & Bin Location</h2>
      <p style={{ color: '#666' }}>Struktur gudang → zona → rak → bin, kapasitas dan jenis material yang diizinkan, penempatan (putaway), picking, dan perpindahan antar-bin.{!admin && ' (Struktur hanya dapat diubah oleh Admin.)'}</p>
      <TabBar tabs={[['master', 'Gudang & bin'], ['map', 'Peta lokasi'], ['putaway', 'Putaway & pindah bin'], ['bal', 'Saldo per lokasi']]} value={tab} onChange={setTab} />
      {tab === 'master' && <Master admin={admin} />}
      {tab === 'map' && <LocMap />}
      {tab === 'putaway' && <Putaway admin={admin} />}
      {tab === 'bal' && <Balances />}
    </div>
  );
}

function Master({ admin }) {
  const ref = useInvRef();
  const [msg, setMsg] = useState(null);
  const [wf, setWf] = useState(null);
  const [wEdit, setWEdit] = useState(null);
  const [sel, setSel] = useState('');
  const [bf, setBf] = useState(null);
  const [bEdit, setBEdit] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });

  const saveW = async () => {
    try {
      if (wEdit) await api.put(`/warehouses/${wEdit}`, wf); else await api.post('/warehouses', wf);
      setWf(null); setWEdit(null); await ref.reload(); ok('Gudang tersimpan.');
    } catch (e) { err(e.message); }
  };
  const saveB = async () => {
    try {
      const body = { ...bf, warehouseId: sel, capacity: Number(bf.capacity || 0), allowedTypes: parseList(bf.allowedTypes.replace(/;/g, ',')) };
      if (bEdit) await api.put(`/bin-locations/${bEdit}`, body); else await api.post('/bin-locations', body);
      setBf(null); setBEdit(null); await ref.reload(); ok('Bin tersimpan.');
    } catch (e) { err(e.message); }
  };
  const del = async (path, text) => { if (window.confirm(text)) { try { await api.del(path); await ref.reload(); } catch (e) { err(e.message); } } };
  const bins = ref.bins.filter((b) => b.warehouseId === sel);

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <h4 style={{ margin: '4px 0' }}>Gudang</h4>
      {admin && !wf && <button onClick={() => { setWEdit(null); setWf({ code: '', name: '', type: 'main', address: '', city: '', manager: '', active: true, notes: '' }); }} style={btn('#28a745')} data-testid="new-wh">+ Gudang</button>}
      {wf && (
        <div style={{ background: '#f9f9f9', padding: '12px', border: '1px solid #ddd', borderRadius: '6px', margin: '8px 0' }}>
          <Grid>
            <FormField label="Kode *" basis="12%"><input value={wf.code} onChange={(e) => setWf({ ...wf, code: e.target.value })} style={inputStyle} data-testid="wh-code" /></FormField>
            <FormField label="Nama *" basis="24%"><input value={wf.name} onChange={(e) => setWf({ ...wf, name: e.target.value })} style={inputStyle} data-testid="wh-name" /></FormField>
            <FormField label="Jenis" basis="14%"><select value={wf.type} onChange={(e) => setWf({ ...wf, type: e.target.value })} style={inputStyle}>{Object.entries(WH_TYPES).map(([k, v]) => <option key={k} value={k}>{v}</option>)}</select></FormField>
            <FormField label="Kota" basis="14%"><input value={wf.city} onChange={(e) => setWf({ ...wf, city: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Penanggung jawab" basis="18%"><input value={wf.manager} onChange={(e) => setWf({ ...wf, manager: e.target.value })} style={inputStyle} /></FormField>
            <FormField label="Aktif" basis="6%"><input type="checkbox" checked={wf.active !== false} onChange={(e) => setWf({ ...wf, active: e.target.checked })} /></FormField>
            <FormField label="Alamat" basis="100%"><input value={wf.address} onChange={(e) => setWf({ ...wf, address: e.target.value })} style={inputStyle} /></FormField>
          </Grid>
          <button onClick={saveW} style={btn('#007bff')} data-testid="save-wh">Simpan</button><button onClick={() => { setWf(null); setWEdit(null); }} style={btn('#6c757d')}>Batal</button>
        </div>
      )}
      <table style={tableStyle}>
        <thead><tr>{['Kode', 'Nama', 'Jenis', 'Kota', 'Penanggung jawab', 'Bin', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {ref.allWhs.map((w) => (
            <tr key={w.id} style={{ background: sel === w.id ? '#eef6ff' : undefined }} data-testid={`wh-row-${w.code}`}>
              <td style={cell}><b>{w.code}</b></td><td style={cell}>{w.name}</td><td style={cell}>{WH_TYPES[w.type]}</td><td style={cell}>{w.city}</td><td style={cell}>{w.manager}</td>
              <td style={cell}>{ref.bins.filter((b) => b.warehouseId === w.id).length}</td><td style={cell}>{w.active === false ? 'Nonaktif' : 'Aktif'}</td>
              <td style={cell}>
                <button onClick={() => setSel(w.id)} style={btn('#17a2b8')} data-testid={`sel-wh-${w.code}`}>Kelola bin</button>
                {admin && <button onClick={() => { setWEdit(w.id); setWf({ code: w.code, name: w.name, type: w.type, address: w.address || '', city: w.city || '', manager: w.manager || '', active: w.active !== false, notes: w.notes || '' }); }} style={btn('#6c757d')}>Ubah</button>}
                {admin && <button onClick={() => del(`/warehouses/${w.id}`, `Hapus gudang ${w.code}?`)} style={btn('#dc3545')}>Hapus</button>}
              </td>
            </tr>
          ))}
          {ref.allWhs.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada gudang.</td></tr>}
        </tbody>
      </table>

      {sel && (
        <>
          <h4 style={{ margin: '16px 0 4px' }}>Bin location — {ref.allWhs.find((w) => w.id === sel)?.name}</h4>
          {admin && !bf && <button onClick={() => { setBEdit(null); setBf({ code: '', zone: '', rack: '', level: '', capacity: '', allowedTypes: '', active: true, blocked: false, notes: '' }); }} style={btn('#28a745')} data-testid="new-bin">+ Bin</button>}
          {bf && (
            <div style={{ background: '#f9f9f9', padding: '12px', border: '1px solid #ddd', borderRadius: '6px', margin: '8px 0' }}>
              <Grid>
                <FormField label="Kode bin *" basis="14%"><input value={bf.code} onChange={(e) => setBf({ ...bf, code: e.target.value })} style={inputStyle} data-testid="bin-code" /></FormField>
                <FormField label="Zona" basis="10%"><input value={bf.zone} onChange={(e) => setBf({ ...bf, zone: e.target.value })} style={inputStyle} data-testid="bin-zone" /></FormField>
                <FormField label="Rak" basis="10%"><input value={bf.rack} onChange={(e) => setBf({ ...bf, rack: e.target.value })} style={inputStyle} data-testid="bin-rack" /></FormField>
                <FormField label="Level" basis="8%"><input value={bf.level} onChange={(e) => setBf({ ...bf, level: e.target.value })} style={inputStyle} /></FormField>
                <FormField label="Kapasitas (unit, 0 = bebas)" basis="16%"><input type="number" min="0" value={bf.capacity} onChange={(e) => setBf({ ...bf, capacity: e.target.value })} style={inputStyle} data-testid="bin-cap" /></FormField>
                <FormField label="Jenis material diizinkan (pisah koma; kosong = semua)" basis="30%"><input value={Array.isArray(bf.allowedTypes) ? bf.allowedTypes.join(', ') : bf.allowedTypes} onChange={(e) => setBf({ ...bf, allowedTypes: e.target.value })} style={inputStyle} data-testid="bin-types" /></FormField>
                <FormField label="Aktif" basis="6%"><input type="checkbox" checked={bf.active !== false} onChange={(e) => setBf({ ...bf, active: e.target.checked })} /></FormField>
                <FormField label="Blokir" basis="6%"><input type="checkbox" checked={!!bf.blocked} onChange={(e) => setBf({ ...bf, blocked: e.target.checked })} /></FormField>
              </Grid>
              <button onClick={saveB} style={btn('#007bff')} data-testid="save-bin">Simpan</button><button onClick={() => { setBf(null); setBEdit(null); }} style={btn('#6c757d')}>Batal</button>
            </div>
          )}
          <table style={tableStyle}>
            <thead><tr>{['Bin', 'Zona', 'Rak', 'Level', 'Kapasitas', 'Jenis diizinkan', 'Status', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
            <tbody>
              {bins.map((b) => (
                <tr key={b.id} data-testid={`bin-row-${b.code}`}>
                  <td style={cell}><b>{b.code}</b></td><td style={cell}>{b.zone}</td><td style={cell}>{b.rack}</td><td style={cell}>{b.level}</td><td style={cell}>{b.capacity || 'bebas'}</td>
                  <td style={cell}>{(b.allowedTypes || []).join(', ') || 'semua'}</td><td style={cell}>{b.blocked ? 'Diblokir' : b.active === false ? 'Nonaktif' : 'Aktif'}</td>
                  <td style={cell}>{admin && <>
                    <button onClick={() => { setBEdit(b.id); setBf({ code: b.code, zone: b.zone || '', rack: b.rack || '', level: b.level || '', capacity: b.capacity || '', allowedTypes: (b.allowedTypes || []).join(', '), active: b.active !== false, blocked: !!b.blocked, notes: b.notes || '' }); }} style={btn('#6c757d')}>Ubah</button>
                    <button onClick={() => del(`/bin-locations/${b.id}`, `Hapus bin ${b.code}?`)} style={btn('#dc3545')}>Hapus</button></>}</td>
                </tr>
              ))}
              {bins.length === 0 && <tr><td colSpan={8} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada bin pada gudang ini.</td></tr>}
            </tbody>
          </table>
        </>
      )}
    </div>
  );
}

function LocMap() {
  const ref = useInvRef();
  const [wh, setWh] = useState('');
  const [map, setMap] = useState(null);
  const [error, setError] = useState('');
  useEffect(() => {
    if (!wh) { setMap(null); return; }
    api.get(`/warehouses/${wh}/map`).then((m) => { setMap(m); setError(''); }).catch((e) => setError(e.message));
  }, [wh]);
  const color = (u, cap, blocked) => (blocked ? '#e2e3e5' : cap === 0 ? '#d1ecf1' : u >= 90 ? '#f8d7da' : u >= 60 ? '#fff3cd' : '#d4edda');
  return (
    <div>
      <select value={wh} onChange={(e) => setWh(e.target.value)} style={{ padding: '6px', minWidth: '260px' }} data-testid="map-wh">
        <option value="">— pilih gudang —</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.code} — {w.name}</option>)}
      </select>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      {map && (
        <>
          <p style={{ fontSize: '13px' }}>{map.totals.bins} bin · kapasitas total {map.totals.capacity} · terisi {map.totals.used}{map.unbinnedQty > 0 ? ` · ${map.unbinnedQty} unit tanpa bin` : ''}</p>
          {map.zones.map((z) => (
            <div key={z.zone} style={{ border: '1px solid #ddd', borderRadius: '6px', padding: '8px 12px', margin: '8px 0' }}>
              <b>Zona {z.zone}</b>
              {z.racks.map((rk) => (
                <div key={rk.rack} style={{ margin: '6px 0' }}>
                  <span style={{ fontSize: '12px', color: '#555' }}>Rak {rk.rack || '-'}</span>
                  <div style={{ display: 'flex', flexWrap: 'wrap', gap: '8px', marginTop: '4px' }}>
                    {rk.bins.map((b) => (
                      <div key={b.id} data-testid={`mapbin-${b.code}`} style={{ width: '170px', background: color(b.utilization, b.capacity, b.blocked || !b.active), border: '1px solid #bbb', borderRadius: '5px', padding: '6px 8px', fontSize: '12px' }}>
                        <b>{b.code}</b> {b.level ? `· L${b.level}` : ''}
                        <div>{b.used}{b.capacity ? ` / ${b.capacity} (${b.utilization}%)` : ' unit'}</div>
                        {(b.contents || []).slice(0, 4).map((c, i) => <div key={i} style={{ color: '#333' }}>{c.productName}{c.lotNo ? ` [${c.lotNo}]` : ''}: {c.qty}</div>)}
                        {(b.contents || []).length > 4 && <div>+{b.contents.length - 4} lainnya</div>}
                        {(b.blocked || b.active === false) && <div style={{ color: '#a71d2a' }}>{b.blocked ? 'diblokir' : 'nonaktif'}</div>}
                      </div>
                    ))}
                  </div>
                </div>
              ))}
            </div>
          ))}
        </>
      )}
    </div>
  );
}

function Putaway({ admin }) {
  const ref = useInvRef();
  const summary = useData('/inventory/stock-summary');
  const [msg, setMsg] = useState(null);
  const [pw, setPw] = useState(null);
  const [sugg, setSugg] = useState([]);
  const [alloc, setAlloc] = useState({ warehouseId: '', binId: '' });
  const [mv, setMv] = useState({ warehouseId: '', productId: '', fromBinId: '', toBinId: '', qty: '', lotNo: '', serials: '', note: '' });
  const [pick, setPick] = useState({ warehouseId: '', productId: '', qty: '' });
  const [pickRes, setPickRes] = useState(null);
  const ok = (text) => setMsg({ type: 'ok', text });
  const err = (text) => setMsg({ type: 'err', text });
  const un = summary.data.filter((s) => s.unallocated > 0);

  const suggest = async () => {
    try { setSugg(await api.get(`/inventory/putaway-suggest?warehouseId=${pw.warehouseId}&productId=${pw.productId}&qty=${Number(pw.qty || 0)}`)); } catch (e) { err(e.message); }
  };
  const doPutaway = async () => {
    try {
      await api.post('/inventory/putaway', { productId: pw.productId, warehouseId: pw.warehouseId, binId: pw.binId, qty: Number(pw.qty), lotNo: pw.lotNo, mfgDate: pw.mfgDate, expiryDate: pw.expiryDate, serialNos: parseList(pw.serials), note: pw.note });
      setPw(null); setSugg([]); await Promise.all([summary.reload(), ref.reload()]); ok('Stok berhasil ditempatkan.');
    } catch (e) { err(e.message); }
  };
  const doAlloc = async () => {
    try { const r = await api.post('/inventory/allocate-all', alloc); await summary.reload(); ok(`${r.allocated} material dialokasikan, ${r.skipped} dilewati (batch/serial atau lokasi tidak layak).`); } catch (e) { err(e.message); }
  };
  const doMove = async () => {
    try {
      await api.post('/inventory/bin-moves', { warehouseId: mv.warehouseId, productId: mv.productId, fromBinId: mv.fromBinId, toBinId: mv.toBinId, qty: Number(mv.qty), lotNo: mv.lotNo, serialNos: parseList(mv.serials), note: mv.note });
      ok('Perpindahan bin tercatat.'); setMv({ ...mv, qty: '', serials: '' });
    } catch (e) { err(e.message); }
  };
  const doPick = async () => {
    try { setPickRes(await api.get(`/inventory/pick-suggest?warehouseId=${pick.warehouseId}&productId=${pick.productId}&qty=${Number(pick.qty)}`)); } catch (e) { err(e.message); setPickRes(null); }
  };
  const trk = pw ? ref.trackOf(pw.productId) : 'none';

  return (
    <div>
      <Notice msg={msg} onClose={() => setMsg(null)} />
      <h4 style={{ margin: '4px 0' }}>Stok belum dialokasikan ke gudang/bin</h4>
      <p style={{ fontSize: '12px', color: '#666', margin: '0 0 6px' }}>Stok hasil Goods Receipt atau saldo awal produk berada pada total persediaan tetapi belum memiliki lokasi. Tempatkan (putaway) ke gudang/bin.</p>
      <table style={tableStyle}>
        <thead><tr>{['Material', 'Pelacakan', 'Total stok', 'Sudah di gudang', 'Dalam perjalanan', 'Belum dialokasikan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {un.map((s) => (
            <tr key={s.productId} data-testid={`un-${s.name}`}>
              <td style={cell}><b>{s.name}</b> <span style={{ color: '#777', fontSize: '11px' }}>{s.sku}</span></td><td style={cell}>{TRACK_LABEL[s.trackingType]}</td><td style={cell}>{s.total}</td>
              <td style={cell}>{s.allocated}</td><td style={cell}>{s.inTransit}</td><td style={cell}><b>{s.unallocated}</b></td>
              <td style={cell}><button onClick={() => { setSugg([]); setPw({ productId: s.productId, name: s.name, warehouseId: '', binId: '', qty: s.unallocated, lotNo: '', mfgDate: '', expiryDate: '', serials: '', note: '' }); }} style={btn('#28a745')} data-testid={`putaway-${s.name}`}>Tempatkan</button></td>
            </tr>
          ))}
          {un.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#155724' }}>✅ Seluruh stok sudah dialokasikan ke lokasi.</td></tr>}
        </tbody>
      </table>
      {admin && un.length > 0 && (
        <div style={{ marginTop: '8px', fontSize: '13px' }}>
          Alokasikan semua (non-batch/serial) ke:{' '}
          <select value={alloc.warehouseId} onChange={(e) => setAlloc({ warehouseId: e.target.value, binId: '' })} style={{ padding: '5px' }} data-testid="alloc-wh"><option value="">gudang…</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select>{' '}
          <select value={alloc.binId} onChange={(e) => setAlloc({ ...alloc, binId: e.target.value })} style={{ padding: '5px' }} data-testid="alloc-bin"><option value="">bin…</option>{ref.binsOf(alloc.warehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select>{' '}
          <button disabled={!alloc.warehouseId} onClick={doAlloc} style={btn('#6f42c1')} data-testid="alloc-all">Alokasikan semua</button>
        </div>
      )}
      {pw && (
        <Modal title={`Penempatan: ${pw.name}`} onClose={() => setPw(null)} width={820}>
          <Grid>
            <FormField label="Gudang *" basis="30%"><select value={pw.warehouseId} onChange={(e) => { setPw({ ...pw, warehouseId: e.target.value, binId: '' }); setSugg([]); }} style={inputStyle} data-testid="pw-wh"><option value="">— pilih —</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
            <FormField label="Bin" basis="25%"><select value={pw.binId} onChange={(e) => setPw({ ...pw, binId: e.target.value })} style={inputStyle} data-testid="pw-bin"><option value="">— pilih —</option>{ref.binsOf(pw.warehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></FormField>
            <FormField label="Qty *" basis="12%"><input type="number" min="1" value={pw.qty} onChange={(e) => setPw({ ...pw, qty: e.target.value })} style={inputStyle} data-testid="pw-qty" /></FormField>
            {trk === 'batch' && <>
              <FormField label="No. batch *" basis="20%"><input value={pw.lotNo} onChange={(e) => setPw({ ...pw, lotNo: e.target.value })} style={inputStyle} data-testid="pw-lot" /></FormField>
              <FormField label="Tgl produksi" basis="18%"><input type="date" value={pw.mfgDate} onChange={(e) => setPw({ ...pw, mfgDate: e.target.value })} style={inputStyle} /></FormField>
              <FormField label="Kedaluwarsa" basis="18%"><input type="date" value={pw.expiryDate} onChange={(e) => setPw({ ...pw, expiryDate: e.target.value })} style={inputStyle} data-testid="pw-exp" /></FormField>
            </>}
            {trk === 'serial' && <FormField label="Nomor serial (pisah koma/baris; jumlah = qty)" basis="100%"><textarea rows={2} value={pw.serials} onChange={(e) => setPw({ ...pw, serials: e.target.value })} style={inputStyle} data-testid="pw-serials" /></FormField>}
          </Grid>
          <button disabled={!pw.warehouseId} onClick={suggest} style={btn('#17a2b8')} data-testid="pw-suggest">Rekomendasikan bin</button>
          {sugg.length > 0 && (
            <table style={{ ...tableStyle, margin: '8px 0' }}>
              <thead><tr>{['Bin', 'Zona/rak', 'Terisi', 'Sisa', 'Skor', 'Catatan', ''].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
              <tbody>{sugg.slice(0, 8).map((x) => (
                <tr key={x.binId} style={{ background: x.feasible ? undefined : '#fdf1f2' }}><td style={cell}><b>{x.code}</b>{x.hasProduct ? ' ⭐' : ''}</td><td style={cell}>{x.zone}/{x.rack}</td><td style={cell}>{x.used}{x.capacity ? `/${x.capacity}` : ''}</td><td style={cell}>{x.capacity ? x.remaining : '∞'}</td><td style={cell}>{x.score}</td><td style={cell}>{x.reason || (x.hasProduct ? 'sudah berisi material ini' : 'layak')}</td>
                  <td style={cell}>{x.feasible && <button onClick={() => setPw({ ...pw, binId: x.binId })} style={btn('#28a745')}>Pilih</button>}</td></tr>
              ))}</tbody>
            </table>
          )}
          <div style={{ marginTop: '10px' }}><button onClick={doPutaway} style={btn('#007bff')} data-testid="pw-save">Tempatkan stok</button></div>
        </Modal>
      )}

      <h4 style={{ margin: '20px 0 4px' }}>Pindah antar-bin (dalam satu gudang)</h4>
      <Grid>
        <FormField label="Gudang" basis="18%"><select value={mv.warehouseId} onChange={(e) => setMv({ ...mv, warehouseId: e.target.value, fromBinId: '', toBinId: '' })} style={inputStyle} data-testid="mv-wh"><option value="">—</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
        <FormField label="Material" basis="22%"><select value={mv.productId} onChange={(e) => setMv({ ...mv, productId: e.target.value })} style={inputStyle} data-testid="mv-prod"><option value="">—</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormField>
        <FormField label="Dari bin" basis="12%"><select value={mv.fromBinId} onChange={(e) => setMv({ ...mv, fromBinId: e.target.value })} style={inputStyle} data-testid="mv-from"><option value="">—</option>{ref.binsOf(mv.warehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></FormField>
        <FormField label="Ke bin" basis="12%"><select value={mv.toBinId} onChange={(e) => setMv({ ...mv, toBinId: e.target.value })} style={inputStyle} data-testid="mv-to"><option value="">—</option>{ref.binsOf(mv.warehouseId).map((b) => <option key={b.id} value={b.id}>{b.code}</option>)}</select></FormField>
        <FormField label="Qty" basis="8%"><input type="number" min="1" value={mv.qty} onChange={(e) => setMv({ ...mv, qty: e.target.value })} style={inputStyle} data-testid="mv-qty" /></FormField>
        {ref.trackOf(mv.productId) === 'batch' && <FormField label="No. batch" basis="12%"><input value={mv.lotNo} onChange={(e) => setMv({ ...mv, lotNo: e.target.value })} style={inputStyle} /></FormField>}
        {ref.trackOf(mv.productId) === 'serial' && <FormField label="Serial" basis="20%"><input value={mv.serials} onChange={(e) => setMv({ ...mv, serials: e.target.value })} style={inputStyle} /></FormField>}
      </Grid>
      <button onClick={doMove} disabled={!mv.productId || !mv.fromBinId || !mv.toBinId || !mv.qty} style={btn('#007bff')} data-testid="mv-save">Pindahkan</button>

      <h4 style={{ margin: '20px 0 4px' }}>Instruksi picking (FEFO / FIFO)</h4>
      <Grid>
        <FormField label="Gudang" basis="20%"><select value={pick.warehouseId} onChange={(e) => setPick({ ...pick, warehouseId: e.target.value })} style={inputStyle} data-testid="pk-wh"><option value="">—</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select></FormField>
        <FormField label="Material" basis="25%"><select value={pick.productId} onChange={(e) => setPick({ ...pick, productId: e.target.value })} style={inputStyle} data-testid="pk-prod"><option value="">—</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select></FormField>
        <FormField label="Qty dibutuhkan" basis="12%"><input type="number" min="1" value={pick.qty} onChange={(e) => setPick({ ...pick, qty: e.target.value })} style={inputStyle} data-testid="pk-qty" /></FormField>
      </Grid>
      <button onClick={doPick} disabled={!pick.warehouseId || !pick.productId || !pick.qty} style={btn('#17a2b8')} data-testid="pk-go">Buat instruksi picking</button>
      {pickRes && (
        <table style={{ ...tableStyle, marginTop: '8px' }}>
          <thead><tr>{['Ambil dari bin', 'Batch', 'Kedaluwarsa', 'Tersedia', 'Ambil'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
          <tbody>
            {pickRes.picks.map((p, i) => <tr key={i}><td style={cell}><b>{p.binCode || '-'}</b></td><td style={cell}>{p.lotNo || '-'}</td><td style={cell}>{p.expiryDate ? fmtDate(p.expiryDate) : '-'}</td><td style={cell}>{p.available}</td><td style={cell}><b>{p.take}</b></td></tr>)}
            {pickRes.shortfall > 0 && <tr><td colSpan={5} style={{ ...cell, color: '#a71d2a' }}>Kurang {pickRes.shortfall} unit (stok tersedia tidak mencukupi).</td></tr>}
          </tbody>
        </table>
      )}
    </div>
  );
}

function Balances() {
  const ref = useInvRef();
  const [f, setF] = useState({ warehouseId: '', productId: '' });
  const [rows, setRows] = useState([]);
  const [error, setError] = useState('');
  const load = useCallback(async () => {
    try { setRows(await api.get(`/inventory/balances?warehouseId=${f.warehouseId}&productId=${f.productId}`)); setError(''); } catch (e) { setError(e.message); }
  }, [f]);
  useEffect(() => { load(); }, [load]);
  return (
    <div>
      <div style={{ display: 'flex', gap: '8px', marginBottom: '8px', flexWrap: 'wrap' }}>
        <select value={f.warehouseId} onChange={(e) => setF({ ...f, warehouseId: e.target.value })} style={{ padding: '6px' }} data-testid="bal-wh"><option value="">Semua gudang</option>{ref.whs.map((w) => <option key={w.id} value={w.id}>{w.name}</option>)}</select>
        <select value={f.productId} onChange={(e) => setF({ ...f, productId: e.target.value })} style={{ padding: '6px' }}><option value="">Semua material</option>{ref.products.map((p) => <option key={p.id} value={p.id}>{p.name}</option>)}</select>
        <button onClick={() => downloadCsv('saldo-per-lokasi.csv', [['Gudang', 'Bin', 'Zona', 'Material', 'SKU', 'Batch', 'Kedaluwarsa', 'Qty'], ...rows.map((r) => [r.warehouseName, r.binCode, r.zone, r.productName, r.sku, r.lotNo, r.expiryDate, r.qty])])} style={btn('#6c757d')}>Ekspor CSV</button>
      </div>
      {error && <Notice msg={{ type: 'err', text: error }} onClose={() => setError('')} />}
      <table style={tableStyle}>
        <thead><tr>{['Gudang', 'Bin', 'Material', 'Batch', 'Kedaluwarsa', 'Status batch', 'Qty'].map((h) => <th key={h} style={headCell}>{h}</th>)}</tr></thead>
        <tbody>
          {rows.map((r) => <tr key={r.id} data-testid={`bal-${r.productName}-${r.binCode}`}><td style={cell}>{r.warehouseName}</td><td style={cell}>{r.binCode || '-'}</td><td style={cell}>{r.productName}</td><td style={cell}>{r.lotNo || '-'}</td><td style={cell}>{r.expiryDate ? fmtDate(r.expiryDate) : '-'}</td><td style={cell}>{r.lotStatus ? <PStatus status={r.lotStatus} /> : '-'}</td><td style={{ ...cell, textAlign: 'right' }}><b>{r.qty}</b></td></tr>)}
          {rows.length === 0 && <tr><td colSpan={7} style={{ ...cell, textAlign: 'center', color: '#888' }}>Belum ada saldo di lokasi gudang.</td></tr>}
        </tbody>
      </table>
    </div>
  );
}
