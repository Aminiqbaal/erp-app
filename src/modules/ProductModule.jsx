import React, { useState, useEffect } from 'react';
import { auth } from '../firebase';
import { api } from '../api';

export default function ProductModule() {
  const [products, setProducts] = useState([]);
  const [productTypes, setProductTypes] = useState([]);
  
  const [formData, setFormData] = useState({
    name: '',
    sku: '',
    productType: '',
    price: '',
    stock: ''
  });

  const [fieldOrder, setFieldOrder] = useState(['name', 'sku', 'productType', 'price', 'stock']);
  const [fieldWidths, setFieldWidths] = useState({
    name: '50%',
    sku: '50%',
    productType: '50%',
    price: '50%',
    stock: '100%'
  });

  const [allowedCustomFields, setAllowedCustomFields] = useState([]);
  const [customFieldWidths, setCustomFieldWidths] = useState({});
  const [customFieldValues, setCustomFieldValues] = useState({});
  
  const [showSettingsModal, setShowSettingsModal] = useState(false);
  const [showAddForm, setShowAddForm] = useState(false); // State untuk mengontrol form Tambah Data
  const [newAttributeName, setNewAttributeName] = useState('');
  const [editingId, setEditingId] = useState(null);

  const [draggedIndex, setDraggedIndex] = useState(null);

  const currentUser = auth.currentUser;

  useEffect(() => {
    fetchProductTypes();
    fetchProducts();
    if (currentUser) {
      fetchModuleSettings();
    }
  }, [currentUser]);

  const fetchProductTypes = async () => {
    try {
      setProductTypes(await api.get('/product-types'));
    } catch (error) {
      console.error("Gagal mengambil tipe produk:", error);
    }
  };

  const fetchProducts = async () => {
    try {
      setProducts(await api.get('/products'));
    } catch (error) {
      console.error("Gagal mengambil produk:", error);
    }
  };

  const fetchModuleSettings = async () => {
    try {
      const data = await api.get('/module-settings/products');
      if (data.customAttributes) setAllowedCustomFields(data.customAttributes);
      if (data.fieldWidths) setFieldWidths(prev => ({ ...prev, ...data.fieldWidths }));
      if (data.customFieldWidths) setCustomFieldWidths(data.customFieldWidths);
      if (data.fieldOrder) setFieldOrder(data.fieldOrder);
    } catch (error) {
      console.error("Gagal memuat setting modul:", error);
    }
  };

  const handleSaveSettingsToFirestore = async () => {
    try {
      await api.put('/module-settings/products', {
        customAttributes: allowedCustomFields,
        fieldWidths,
        customFieldWidths,
        fieldOrder
      });
      alert("Pengaturan tata letak berhasil disimpan!");
      setShowSettingsModal(false);
    } catch (error) {
      console.error("Gagal menyimpan setting:", error);
    }
  };

  const handleWidthChange = (fieldName, widthValue) => {
    setFieldWidths(prev => ({ ...prev, [fieldName]: widthValue }));
  };

  const handleCustomWidthChange = (attrName, widthValue) => {
    setCustomFieldWidths(prev => ({ ...prev, [attrName]: widthValue }));
  };

  const handleAddAttributeToSettings = () => {
    if (!newAttributeName.trim()) return;
    if (allowedCustomFields.includes(newAttributeName) || fieldOrder.includes(newAttributeName)) {
      alert("Atribut sudah ada!");
      return;
    }
    const updatedCustoms = [...allowedCustomFields, newAttributeName];
    const updatedOrder = [...fieldOrder, newAttributeName];

    setAllowedCustomFields(updatedCustoms);
    setFieldOrder(updatedOrder);
    setCustomFieldWidths(prev => ({ ...prev, [newAttributeName]: '100%' }));
    setNewAttributeName('');
  };

  const handleRemoveAttributeFromSettings = async (attrToRemove) => {
    const updatedCustoms = allowedCustomFields.filter(attr => attr !== attrToRemove);
    const updatedOrder = fieldOrder.filter(field => field !== attrToRemove);
    
    setAllowedCustomFields(updatedCustoms);
    setFieldOrder(updatedOrder);
    
    const updatedCustomWidths = { ...customFieldWidths };
    delete updatedCustomWidths[attrToRemove];
    setCustomFieldWidths(updatedCustomWidths);

    if (currentUser) {
      try {
        await api.put('/module-settings/products', {
          customAttributes: updatedCustoms,
          fieldOrder: updatedOrder,
          customFieldWidths: updatedCustomWidths
        });
      } catch (error) {
        console.error("Gagal menghapus atribut dari database:", error);
      }
    }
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

  const handleInputChange = (field, value) => {
    setFormData(prev => ({ ...prev, [field]: value }));
  };

  const handleCustomInputChange = (attr, value) => {
    setCustomFieldValues(prev => ({ ...prev, [attr]: value }));
  };

  const handleSubmit = async (e) => {
    e.preventDefault();
    if (!formData.name || !formData.productType) {
      alert("Nama produk dan tipe produk wajib diisi!");
      return;
    }

    const standardPayload = {
      name: formData.name,
      sku: formData.sku,
      productType: formData.productType,
      price: Number(formData.price),
      stock: Number(formData.stock)
    };

    const customFieldsPayload = {};
    allowedCustomFields.forEach(attr => {
      if (customFieldValues[attr] && customFieldValues[attr].trim() !== '') {
        customFieldsPayload[attr] = customFieldValues[attr];
      }
    });

    const payload = {
      ...standardPayload,
      customFields: customFieldsPayload
    };

    try {
      if (editingId) {
        await api.put(`/products/${editingId}`, payload);
        alert("Produk berhasil diperbarui!");
      } else {
        await api.post('/products', payload);
        alert("Produk berhasil ditambahkan!");
      }

      resetForm();
      setShowAddForm(false);
      fetchProducts();
    } catch (error) {
      console.error("Gagal menyimpan produk:", error);
      alert(error.message);
    }
  };

  const handleEditClick = (prod) => {
    setEditingId(prod.id);
    setFormData({
      name: prod.name || '',
      sku: prod.sku || '',
      productType: prod.productType || '',
      price: prod.price || '',
      stock: prod.stock || ''
    });
    setCustomFieldValues(prod.customFields || {});
    setShowAddForm(true); // Otomatis buka form saat mode edit
  };

  const resetForm = () => {
    setEditingId(null);
    setFormData({ name: '', sku: '', productType: '', price: '', stock: '' });
    setCustomFieldValues({});
  };

  const handleDeleteProduct = async (id) => {
    if (window.confirm("Hapus produk ini?")) {
      try {
        await api.del(`/products/${id}`);
        fetchProducts();
      } catch (error) {
        alert(error.message);
      }
    }
  };

  const fieldMeta = {
    name: { label: 'Nama Produk', type: 'text', required: true },
    sku: { label: 'SKU', type: 'text', required: false },
    productType: { label: 'Tipe Produk', type: 'select', required: true },
    price: { label: 'Harga', type: 'number', required: false },
    stock: { label: 'Stok', type: 'number', required: false }
  };

  const primaryLabels = { 
    name: 'Nama Produk', 
    sku: 'SKU', 
    productType: 'Tipe Produk', 
    price: 'Harga', 
    stock: 'Stok' 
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
        <h2 style={{ color: '#000', margin: 0 }}>Modul Products</h2>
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

      {/* Modal Setting */}
      {showSettingsModal && (
        <div style={{ background: '#f8f9fa', padding: '20px', margin: '15px 0', borderRadius: '8px', border: '1px solid #ccc', boxShadow: '0 4px 12px rgba(0,0,0,0.1)' }}>
          <h3 style={{ marginTop: 0, color: '#333' }}>⚙️ Pengaturan Layout & Posisi Field Modul</h3>
          <p style={{ fontSize: '13px', color: '#666' }}>
            Tahan dan geser (drag) kotak di bawah ini untuk mengatur urutan posisi semua field. Ubah pilihan persentase untuk mengatur lebarnya.
          </p>

          <div style={{ display: 'flex', gap: '10px', marginBottom: '15px' }}>
            <input 
              type="text" 
              placeholder="Nama Atribut Baru (cth: Warna)" 
              value={newAttributeName} 
              onChange={(e) => setNewAttributeName(e.target.value)}
              style={{ padding: '6px', width: '250px', border: '1px solid #ddd', borderRadius: '4px' }}
            />
            <button onClick={handleAddAttributeToSettings} style={{ background: '#28a745', color: 'white', border: 'none', padding: '6px 12px', cursor: 'pointer', borderRadius: '4px', fontWeight: 'bold' }}>Tambah Atribut</button>
          </div>
          
          <div style={{ display: 'flex', flexWrap: 'wrap', gap: '12px', background: '#fff', padding: '15px', border: '1px solid #ddd', borderRadius: '6px', margin: '15px 0' }}>
            {fieldOrder.map((fieldKey, index) => {
              const isCustom = allowedCustomFields.includes(fieldKey);
              const labelName = isCustom ? fieldKey : (primaryLabels[fieldKey] || fieldKey);
              const widthVal = isCustom ? (customFieldWidths[fieldKey] || '100%') : (fieldWidths[fieldKey] || '100%');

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
                    {isCustom && (
                      <button onClick={() => handleRemoveAttributeFromSettings(fieldKey)} style={{ background: '#dc3545', color: 'white', border: 'none', padding: '1px 5px', fontSize: '10px', cursor: 'pointer', borderRadius: '3px' }}>Hapus</button>
                    )}
                  </div>
                  <span style={{ fontSize: '13px', fontWeight: 'bold', display: 'block', marginBottom: '6px' }}>{labelName}</span>
                  <select 
                    value={widthVal} 
                    onChange={(e) => {
                      if (isCustom) {
                        handleCustomWidthChange(fieldKey, e.target.value);
                      } else {
                        handleWidthChange(fieldKey, e.target.value);
                      }
                    }}
                    style={{ width: '100%', padding: '5px' }}
                  >
                    <option value="100%">1 Baris Penuh (100%)</option>
                    <option value="75%">75%</option>
                    <option value="50%">2 Kolom / Baris (50%)</option>
                    <option value="33.33%">3 Kolom / Baris (33.33%)</option>
                    <option value="25%">4 Kolom / Baris (25%)</option>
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

      {/* Form Tambah/Edit Produk (Hanya tampil jika showAddForm bernilai true atau sedang mode edit) */}
      {showAddForm && (
        <div style={{ background: '#f9f9f9', padding: '20px', marginBottom: '20px', borderRadius: '8px', border: editingId ? '2px solid #ffc107' : '1px solid #ddd', marginTop: '15px' }}>
          <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center' }}>
            <h3 style={{ marginTop: 0 }}>{editingId ? 'Edit Produk' : 'Tambah Produk Baru'}</h3>
            <button 
              onClick={() => { setShowAddForm(false); resetForm(); }}
              style={{ background: 'transparent', border: 'none', fontSize: '18px', cursor: 'pointer', fontWeight: 'bold' }}
            >
              ✕
            </button>
          </div>
          
          <form onSubmit={handleSubmit} style={{ display: 'flex', flexWrap: 'wrap', gap: '15px', marginTop: '10px' }}>
            {fieldOrder.map((fieldKey) => {
              const isCustom = allowedCustomFields.includes(fieldKey);

              if (!isCustom) {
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
                    {meta.type === 'select' ? (
                      <select 
                        value={formData[fieldKey]} 
                        onChange={(e) => handleInputChange(fieldKey, e.target.value)} 
                        required={meta.required} 
                        style={{ width: '100%', padding: '8px', boxSizing: 'border-box' }}
                      >
                        <option value="">-- Pilih Tipe Produk --</option>
                        {productTypes.map((type) => (
                          <option key={type.id} value={type.name || type.id}>{type.name || type.id}</option>
                        ))}
                      </select>
                    ) : (
                      <input 
                        type={meta.type} 
                        value={formData[fieldKey]} 
                        onChange={(e) => handleInputChange(fieldKey, e.target.value)} 
                        required={meta.required} 
                        style={{ width: '100%', padding: '8px', boxSizing: 'border-box' }} 
                      />
                    )}
                  </div>
                );
              } else {
                const customWidth = customFieldWidths[fieldKey] || '100%';
                return (
                  <div 
                    key={fieldKey} 
                    style={{ 
                      flexBasis: getFlexBasis(customWidth), 
                      flexGrow: 1,
                      boxSizing: 'border-box'
                    }}
                  >
                    <label style={{ display: 'block', marginBottom: '5px' }}><b>{fieldKey}:</b></label>
                    <input 
                      type="text" 
                      value={customFieldValues[fieldKey] || ''} 
                      onChange={(e) => handleCustomInputChange(fieldKey, e.target.value)}
                      placeholder={`Masukkan ${fieldKey}...`}
                      style={{ width: '100%', padding: '8px', boxSizing: 'border-box' }}
                    />
                  </div>
                );
              }
            })}

            <div style={{ width: '100%', display: 'flex', gap: '10px', marginTop: '10px' }}>
              <button type="submit" style={{ background: editingId ? '#ffc107' : '#007bff', color: editingId ? '#000' : 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', fontWeight: 'bold', borderRadius: '4px' }}>
                {editingId ? 'Update Produk' : 'Simpan Produk'}
              </button>
              <button type="button" onClick={() => { setShowAddForm(false); resetForm(); }} style={{ background: '#6c757d', color: 'white', padding: '9px 18px', border: 'none', cursor: 'pointer', borderRadius: '4px' }}>Batal</button>
            </div>
          </form>
        </div>
      )}

      {/* Tabel Data Produk */}
      <h3 style={{ marginTop: '25px' }}>Daftar Produk</h3>
      <table border="1" cellPadding="10" style={{ width: '100%', borderCollapse: 'collapse' }}>
        <thead>
          <tr style={{ background: '#eee' }}>
            <th>Nama Produk</th>
            <th>SKU</th>
            <th>Tipe</th>
            <th>Harga</th>
            <th>Stok</th>
            
            {allowedCustomFields.map((attr) => (
              <th key={attr}>{attr}</th>
            ))}

            <th>Aksi</th>
          </tr>
        </thead>
        <tbody>
          {products.length === 0 ? (
            <tr>
              <td colSpan={6 + allowedCustomFields.length} style={{ textAlign: 'center' }}>
                Belum ada data produk.
              </td>
            </tr>
          ) : (
            products.map((prod) => (
              <tr key={prod.id}>
                <td>{prod.name}</td>
                <td>{prod.sku || '-'}</td>
                <td>{prod.productType}</td>
                <td>{prod.price}</td>
                <td><b>{prod.stock}</b></td>
                
                {allowedCustomFields.map((attr) => (
                  <td key={attr}>
                    {prod.customFields && prod.customFields[attr] ? prod.customFields[attr] : '-'}
                  </td>
                ))}

                <td>
                  <button onClick={() => handleEditClick(prod)} style={{ background: '#ffc107', border: 'none', padding: '5px 8px', cursor: 'pointer', marginRight: '5px' }}>Edit</button>
                  <button onClick={() => handleDeleteProduct(prod.id)} style={{ background: '#dc3545', color: 'white', border: 'none', padding: '5px 8px', cursor: 'pointer' }}>Hapus</button>
                </td>
              </tr>
            ))
          )}
        </tbody>
      </table>
    </div>
  );
}