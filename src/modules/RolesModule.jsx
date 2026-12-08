import React, { useState, useEffect, useRef } from 'react';
import { api } from '../api';
import { btn } from '../components/hrShared';

// Checkbox tiga keadaan (semua / sebagian / tidak ada) untuk baris modul.
function TriCheck({ checked, indeterminate, disabled, onChange, children }) {
  const ref = useRef(null);
  useEffect(() => {
    if (ref.current) ref.current.indeterminate = !!indeterminate;
  }, [indeterminate]);
  return (
    <label style={{ display: 'inline-flex', alignItems: 'center', gap: '8px', cursor: disabled ? 'default' : 'pointer' }}>
      <input ref={ref} type="checkbox" checked={checked} disabled={disabled} onChange={onChange} />
      {children}
    </label>
  );
}

const sameSet = (a, b) => a.length === b.length && a.every((x) => b.includes(x));

/**
 * Roles (Super Admin): atur menu & modul apa saja yang boleh dipakai tiap role.
 * Super Admin selalu penuh dan tidak bisa diubah. Menu sistem (Users, User Registration, Roles) tetap.
 */
export default function RolesModule() {
  const [data, setData] = useState(null);
  const [loading, setLoading] = useState(true);
  const [selected, setSelected] = useState('admin');
  const [draft, setDraft] = useState([]);
  const [saving, setSaving] = useState(false);
  const [savedAt, setSavedAt] = useState(null);

  const load = async () => {
    try {
      const res = await api.get('/roles');
      setData(res);
      return res;
    } catch (error) {
      console.error('Gagal mengambil roles:', error);
      alert(error.message);
      return null;
    } finally {
      setLoading(false);
    }
  };

  useEffect(() => {
    load().then((res) => {
      const r = res?.roles.find((x) => x.role === 'admin');
      if (r) setDraft(r.menus);
    });
  }, []);

  if (loading) return <div style={{ padding: '20px', textAlign: 'center', color: '#666' }}>Memuat roles...</div>;
  if (!data) return <div style={{ padding: '20px', color: '#d32f2f' }}>Gagal memuat data roles.</div>;

  const role = data.roles.find((r) => r.role === selected);
  const dirty = !role.locked && !sameSet(draft, role.menus);
  const allIds = data.catalog.flatMap((m) => m.items.map((i) => i.id));

  const choose = (r) => {
    if (r.role === selected) return;
    if (dirty && !window.confirm('Ada perubahan yang belum disimpan. Buang perubahan?')) return;
    setSelected(r.role);
    setDraft(r.menus);
    setSavedAt(null);
  };

  const toggleItem = (id) => setDraft((d) => (d.includes(id) ? d.filter((x) => x !== id) : [...d, id]));
  const toggleModule = (mod) => {
    const ids = mod.items.map((i) => i.id);
    const all = ids.every((id) => draft.includes(id));
    setDraft((d) => (all ? d.filter((x) => !ids.includes(x)) : [...new Set([...d, ...ids])]));
  };

  const replaceRole = (updated) => setData((d) => ({ ...d, roles: d.roles.map((r) => (r.role === updated.role ? updated : r)) }));

  const save = async () => {
    setSaving(true);
    try {
      const updated = await api.put(`/roles/${selected}`, { menus: draft });
      replaceRole(updated);
      setDraft(updated.menus);
      setSavedAt(new Date());
    } catch (error) {
      alert(error.message);
    } finally {
      setSaving(false);
    }
  };

  const reset = async () => {
    if (!window.confirm(`Kembalikan akses ${role.label} ke pengaturan bawaan?`)) return;
    setSaving(true);
    try {
      const updated = await api.post(`/roles/${selected}/reset`, {});
      replaceRole(updated);
      setDraft(updated.menus);
      setSavedAt(new Date());
    } catch (error) {
      alert(error.message);
    } finally {
      setSaving(false);
    }
  };

  const roleLabel = (key) => data.roles.find((r) => r.role === key)?.label || key;

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <h2 style={{ color: '#000', marginTop: 0 }}>Roles & Hak Akses Menu</h2>
      <p style={{ fontSize: '13px', color: '#666', marginTop: 0 }}>
        Tentukan modul dan menu apa saja yang boleh dipakai tiap role. Pembatasan juga diterapkan di server, bukan hanya menyembunyikan menu.
        User perlu memuat ulang halaman untuk melihat perubahan menu.
      </p>

      <div style={{ display: 'flex', gap: '20px', flexWrap: 'wrap', alignItems: 'flex-start' }}>
        {/* Daftar role */}
        <div style={{ flex: '0 0 230px' }}>
          {data.roles.map((r) => (
            <button
              key={r.role}
              data-testid={`role-${r.role}`}
              onClick={() => choose(r)}
              style={{
                display: 'block', width: '100%', textAlign: 'left', padding: '10px 12px', marginBottom: '6px', cursor: 'pointer',
                border: selected === r.role ? '2px solid #d32f2f' : '1px solid #ddd', borderRadius: '6px',
                background: selected === r.role ? '#ffebee' : '#fff',
              }}
            >
              <b style={{ color: selected === r.role ? '#d32f2f' : '#222' }}>{r.label}</b>
              <div style={{ fontSize: '11px', color: '#777', marginTop: '2px' }}>
                {r.userCount} user aktif · {r.locked ? 'akses penuh' : r.custom ? 'kustom' : 'bawaan'}
              </div>
            </button>
          ))}
        </div>

        {/* Matriks akses */}
        <div style={{ flex: '1 1 420px', minWidth: 0 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: '10px', marginBottom: '10px', flexWrap: 'wrap' }}>
            <h3 style={{ margin: 0 }}>Akses: {role.label}</h3>
            {role.locked && <span style={{ background: '#e2e3e5', color: '#383d41', padding: '2px 9px', borderRadius: '10px', fontSize: '12px' }}>🔒 tidak dapat diubah</span>}
            {!role.locked && (
              <div style={{ marginLeft: 'auto', display: 'flex', gap: '6px' }}>
                <button onClick={() => setDraft(allIds)} style={btn('#6c757d')}>Pilih semua</button>
                <button onClick={() => setDraft([])} style={btn('#6c757d')}>Kosongkan</button>
              </div>
            )}
          </div>

          {data.catalog.map((mod) => {
            const ids = mod.items.map((i) => i.id);
            const on = role.locked ? ids : ids.filter((id) => draft.includes(id));
            return (
              <div key={mod.key} style={{ border: '1px solid #ddd', borderRadius: '6px', marginBottom: '10px', overflow: 'hidden' }}>
                <div style={{ background: '#f5f5f5', padding: '9px 12px', fontWeight: 'bold' }}>
                  <TriCheck checked={on.length === ids.length} indeterminate={on.length > 0 && on.length < ids.length} disabled={role.locked} onChange={() => toggleModule(mod)}>
                    {mod.label}
                  </TriCheck>
                </div>
                <div style={{ padding: '6px 12px 8px 34px' }}>
                  {mod.items.map((it) => (
                    <div key={it.id} style={{ padding: '4px 0' }}>
                      <label style={{ display: 'inline-flex', alignItems: 'center', gap: '8px', fontSize: '13px', cursor: role.locked ? 'default' : 'pointer' }}>
                        <input type="checkbox" data-testid={`perm-${it.id}`} checked={role.locked || draft.includes(it.id)} disabled={role.locked} onChange={() => toggleItem(it.id)} />
                        {it.label}
                      </label>
                    </div>
                  ))}
                </div>
              </div>
            );
          })}

          <div style={{ border: '1px dashed #bbb', borderRadius: '6px', padding: '10px 12px', fontSize: '12px', color: '#555', marginBottom: '12px' }}>
            <b>Menu sistem (tetap, tidak bisa diatur):</b>
            <ul style={{ margin: '6px 0 0', paddingLeft: '18px' }}>
              {data.system.map((m) => (
                <li key={m.id}>{m.label}: {m.roles.map(roleLabel).join(', ')}</li>
              ))}
            </ul>
          </div>

          {!role.locked && (
            <div style={{ display: 'flex', gap: '8px', alignItems: 'center', flexWrap: 'wrap' }}>
              <button onClick={save} disabled={!dirty || saving} style={{ ...btn(dirty ? '#007bff' : '#9bbbe0'), padding: '9px 18px', fontWeight: 'bold', cursor: dirty ? 'pointer' : 'not-allowed' }}>
                {saving ? 'Menyimpan...' : '💾 Simpan'}
              </button>
              <button onClick={() => setDraft(role.menus)} disabled={!dirty || saving} style={{ ...btn('#6c757d'), padding: '9px 14px' }}>Batalkan perubahan</button>
              {role.custom && <button onClick={reset} disabled={saving} style={{ ...btn('#ffc107', '#000'), padding: '9px 14px' }}>↩ Kembalikan ke bawaan</button>}
              {dirty && <span style={{ fontSize: '12px', color: '#d32f2f' }}>● belum disimpan</span>}
              {!dirty && savedAt && <span style={{ fontSize: '12px', color: '#28a745' }}>✓ tersimpan {savedAt.toLocaleTimeString('id-ID')}</span>}
            </div>
          )}
        </div>
      </div>
    </div>
  );
}
