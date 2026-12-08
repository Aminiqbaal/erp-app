import React, { useState, useEffect } from 'react';
import { auth } from '../firebase';
import { api } from '../api';

export default function ProductTypeModule() {
  const [productTypes, setProductTypes] = useState([]);
  const [typeName, setTypeName] = useState('');
  const [typeDescription, setTypeDescription] = useState('');
  const [editingId, setEditingId] = useState(null);
  
  const [showAddForm, setShowAddForm] = useState(false);
  const [showSettingsModal, setShowSettingsModal] = useState(false);

  // State untuk Pengaturan Layout & Lebar Field/Kolom
  const [fieldOrder, setFieldOrder] = useState(['name', 'description']);
  const [fieldWidths, setFieldWidths] = useState({
    name: '50%',
    description: '50%'
  });
  const [draggedIndex, setDraggedIndex] = useState(null);

  const currentUser = auth.currentUser;

  useEffect(() => {
    fetchProductTypes();
    if (currentUser) {
      fetchModuleSettings();
    }
  }, [currentUser]);

  const fetchProductTypes = async () => {
    try {
      setProductTypes(await api.get('/product-types'));
    } catch (error) {
      console.error("Gagal mengambil data product_type:", error);
    }
  };

  const fetchModuleSettings = async () => {
    try {
      const data = await api.get('/module-settings/product_type');
      if (data.fieldWidths) setFieldWidths(prev => ({ ...prev, ...data.fieldWidths }));
      if (data.fieldOrder) setFieldOrder(data.fieldOrder);
    } catch (error) {
      console.error("Gagal memuat setting modul:", error);
    }
  };

  const handleSaveSettingsToFirestore = async () => {
    try {
      await api.put('/module-settings/product_type', { fieldWidths, fieldOrder });
      alert("Pengaturan tata letak berhasil disimpan!");
      setShowSettingsModal(false);
    } catch (error) {
      console.error("Gagal menyimpan setting:", error);
    }
  };

  const handleWidthChange = (fieldName, widthValue) => {
    setFieldWidths(prev => ({ ...prev, [fieldName]: widthValue }));
  };

  const handleDragStart = (index) => {
    setDraggedIndex(index);
  };

  const handleDrop = (targetIndex) => {
    const reordered = [...fieldOrder];
    const draggedItem = reordered.splice(draggedIndex, 1)[0];
    reordered.splice(targetIndex, 0, draggedItem);
    setFieldOrder(reordered);
    setDraggedIndex(null);
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!typeName.trim()) {
      alert("Nama tipe produk wajib diisi!");
      return;
    }

    try {
      if (editingId) {
        await api.put(`/product-types/${editingId}`, { name: typeName, description: typeDescription });
        alert("Tipe produk berhasil diperbarui!");
      } else {
        await api.post('/product-types', { name: typeName, description: typeDescription });
        alert("Tipe produk berhasil ditambahkan!");
      }

      resetForm();
      setShowAddForm(false);
      fetchProductTypes();
    } catch (error) {
      console.error("Gagal menyimpan tipe produk:", error);
      alert(error.message);
    }
  };

  const handleEditClick = (type) => {
    setEditingId(type.id);
    setTypeName(type.name || '');
    setTypeDescription(type.description || '');
    setShowAddForm(true);
  };

  const resetForm = () => {
    setEditingId(null);
    setTypeName('');
    setTypeDescription('');
  };

  const handleDeleteType = async (id) => {
    if (window.confirm("Apakah Anda yakin ingin menghapus tipe produk ini?")) {
      try {
        await api.del(`/product-types/${id}`);
        fetchProductTypes();
      } catch (error) {
        console.error("Gagal menghapus tipe produk:", error);
        alert(error.message);
      }
    }
  };

  const fieldMeta = {
    name: { label: 'Nama Tipe Produk', type: 'text', required: true, placeholder: 'Contoh: Bahan, Elektronik, dll.' },
    description: { label: 'Deskripsi (Opsional)', type: 'text', required: false, placeholder: 'Keterangan singkat...' }
  };

  const getFlexBasis = (widthStr) => {
    switch (widthStr) {
      case '25%': return '23%';
      case '33.33%': return '31%';
      case '50%': return '48%';
      case '75%': return '74%';
      case '100%': default: return '100%';
    }
  };

  return (
    <div style={{ padding: '20px', fontFamily: 'Arial, sans-serif' }}>
      <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
        <h2 style={{ color: '#000', margin: 0 }}>Modul Tipe Produk</h2>
        <div style={{ display: 'flex', gap: '10px' }}>
          <button 
            onClick={() => { resetForm(); setShowAddForm(!showAddForm); }}
            style={{ background: '#007bff', color: 'white', border: 'none', padding: '8px 12px', borderRadius: '4px', cursor: 'pointer', fontWeight: 'bold' }}
          >
            ➕ Add Data
          </button>
          <button 
            onClick={() => setShowSettingsModal(!showSettingsModal)}
            style={{ background: '#6c757d', color: 'white', border: 'none', padding: '8px 12px', borderRadius: '4px', cursor: 'pointer' }}
          >
            ⚙️ Setting
          </button>
        </div>
      </div>

      {/* Modal Setting Layout */}
      {showSettingsModal && (
        <div style={{ background: '#f8f9fa', padding: '20px', margin: '15px 0', borderRadius: '8px', border: '1px solid #ccc', boxShadow: '0 4px 12px rgba(0,0,0,0.1)' }}>
          <h3 style={{ marginTop: 0, color: '#333' }}>⚙️ Pengaturan Layout & Posisi Field Modul</h3>
          <p style={{ fontSize: '13px', color: '#666' }}>
            Tahan dan geser (drag) kotak di bawah ini untuk mengatur urutan posisi field. Ubah pilihan persentase untuk mengatur lebarnya.
          </p>
          
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', background: '#fff', padding: '15px', border: '1px solid #ddd', borderRadius: '6px', margin: '15px 0' }}>
            {fieldOrder.map((fieldKey, index) => {
              const meta = fieldMeta[fieldKey];
              if (!meta) return null;
              const widthVal = fieldWidths[fieldKey] || '100%';

              return (
                <div 
                  key={fieldKey}
                  draggable
                  onDragStart={() => handleDragStart(index)}
                  onDragOver={(e) => e.preventDefault()}
                  onDrop={() => handleDrop(index)}
                  style={{ 
                    flexBasis: getFlexBasis(widthVal), 
                    flexGrow: 1,
                    background: '#f1f3f5', 
                    padding: '10px', 
                    border: '2px dashed #007bff', 
                    borderRadius: '6px', 
                    cursor: 'grab', 
                    userSelect: 'none',
                    boxSizing: 'border-box'
                  }}
                >
                  <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', marginBottom: '2px' }}>
                    <span style={{ fontSize: '10px', fontWeight: 'bold', color: '#007bff' }}>↕ Geser Posisi ({index + 1})</span>
                  </div>
                  <span style={{ fontSize: '13px', fontWeight: 'bold', display: 'block', marginBottom: '6px' }}>{meta.label}</span>
                  <select 
                    value={widthVal} 
                    onChange={(e) => handleWidthChange(fieldKey, e.target.value)}
                    style={{ width: '100%', padding: '5px' }}
                  >
                    <option value="100%">1 Baris Penuh (100%)</option>
                    <option value="50%">2 Kolom / Baris (50%)</option>
                  </select>
                </div>
              );
            })}
          </div>

          <div style={{ display: 'flex', gap: '10px', marginTop: '20px' }}>
            <button 
              onClick={handleSaveSettingsToFirestore} 
              style={{ background: '#28a745', color: 'white', border: 'none', padding: '9px 18px', borderRadius: '4px', cursor: 'pointer', fontWeight: 'bold' }}
            >
              Simpan Pengaturan
            </button>
            <button 
              onClick={() => setShowSettingsModal(false)} 
              style={{ background: '#6c757d', color: 'white', border: 'none', padding: '9px 18px', borderRadius: '4px', cursor: 'pointer' }}
            >
              Batal
            </button>
          </div>
        </div>
      )}

      {/* Form Tambah / Edit Tipe Produk */}
      {showAddForm && (
        <div style={{ background: '#f9f9f9', padding: '20px', margin: '20px 0', borderRadius: '8px', border: editingId ? '2px solid #ffc107' : '1px solid #ddd' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h3 style={{ marginTop: 0 }}>{editingId ? 'Edit Tipe Produk' : 'Tambah Tipe Produk Baru'}</h3>
            <button 
              onClick={() => { setShowAddForm(false); resetForm(); }}
              style={{ background: 'transparent', border: 'none', fontSize: '18px', cursor: 'pointer', fontWeight: 'bold' }}
            >
              ✕
            </button>
          </div>

          <form onSubmit={handleSubmit} style={{ display: 'flex', flexWrap: 'wrap', gap: '15px', marginTop: '10px' }}>
            {fieldOrder.map((fieldKey) => {
              const meta = fieldMeta[fieldKey];
              if (!meta) return null;
              const widthVal = fieldWidths[fieldKey] || '100%';

              return (
                <div 
                  key={fieldKey} 
                  style={{ 
                    flexBasis: getFlexBasis(widthVal), 
                    flexGrow: 1,
                    boxSizing: 'border-box'
                  }}
                >
                  <label style={{ display: 'block', marginBottom: '5px' }}><b>{meta.label}:</b></label>
                  <input 
                    type={meta.type} 
                    value={fieldKey === 'name' ? typeName : typeDescription} 
                    onChange={(e) => {
                      if (fieldKey === 'name') setTypeName(e.target.value);
                      else setTypeDescription(e.target.value);
                    }} 
                    required={meta.required} 
                    placeholder={meta.placeholder}
                    style={{ width: '100%', padding: '8px', boxSizing: 'border-box' }} 
                  />
                </div>
              );
            })}

            <div style={{ width: '100%', display: 'flex', gap: '10px', marginTop: '10px' }}>
              <button type="submit" style={{ background: editingId ? '#ffc107' : '#28a745', color: editingId ? '#000' : 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', fontWeight: 'bold', borderRadius: '4px' }}>
                {editingId ? 'Update Tipe' : 'Simpan Tipe'}
              </button>
              <button type="button" onClick={() => { setShowAddForm(false); resetForm(); }} style={{ background: '#6c757d', color: 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', borderRadius: '4px' }}>
                Batal
              </button>
            </div>
          </form>
        </div>
      )}

      {/* Daftar Tipe Produk */}
      <h3 style={{ marginTop: '25px' }}>Daftar Tipe Produk</h3>
      <table border="1" cellPadding="10" style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ background: '#eee' }}>
            <th>Nama Tipe Produk</th>
            <th>Deskripsi</th>
            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {productTypes.length === 0 ? (
            <tr>
              <td colSpan="3" style={{ textAlign: 'center' }}>Belum ada data tipe produk.</td>
            </tr>
          ) : (
            productTypes.map((type) => (
              <tr key={type.id}>
                <td><b>{type.name}</b></td>
                <td>{type.description || '-'}</td>
                <td>
                  <button 
                    onClick={() => handleEditClick(type)}
                    style={{ background: '#ffc107', color: '#000', border: 'none', padding: '5px 10px', cursor: 'pointer', marginRight: '5px', borderRadius: '3px' }}
                  >
                    Edit
                  </button>
                  <button 
                    onClick={() => handleDeleteType(type.id)}
                    style={{ background: '#dc3545', color: 'white', border: 'none', padding: '5px 10px', cursor: 'pointer', borderRadius: '3px' }}
                  >
                    Hapus
                  </button>
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}