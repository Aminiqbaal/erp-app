import React, { useEffect, useState } from 'react';
import { generateDocPdf, defaultTemplateFor } from '../poPdf';

// Konstanta di luar komponen: default `[]` inline akan berubah identitas tiap render dan memicu efek berulang.
const NO_TEMPLATES = [];

/**
 * Pratinjau PDF dokumen (Purchase Order / Sales Order).
 * - kind      : 'po' (default) atau 'so'
 * - po        : data dokumen yang dirender (PO atau SO)
 * - templates : daftar template tersimpan (untuk dropdown pilihan template)
 * - template  : (opsional) objek template tertentu, mis. yang sedang diedit; bila diisi dropdown disembunyikan
 */
export default function PdfPreviewModal({ po, kind = 'po', templates = NO_TEMPLATES, template = null, onClose }) {
  const initialId = (templates.find((t) => t.isDefault) || templates[0])?.id || '';
  const [templateId, setTemplateId] = useState(initialId);
  const [url, setUrl] = useState('');
  const [error, setError] = useState('');
  const [busy, setBusy] = useState(true);

  useEffect(() => {
    let cancelled = false;
    let objectUrl = '';
    setBusy(true);
    setError('');
    (async () => {
      try {
        const tpl = template || templates.find((t) => t.id === templateId) || defaultTemplateFor(kind);
        const data = await generateDocPdf(po, tpl, kind);
        if (cancelled) return;
        objectUrl = URL.createObjectURL(new Blob([data], { type: 'application/pdf' }));
        setUrl(objectUrl);
      } catch (e) {
        console.error('Gagal membuat PDF:', e);
        if (!cancelled) setError(e.message || 'Gagal membuat PDF');
      } finally {
        if (!cancelled) setBusy(false);
      }
    })();
    return () => {
      cancelled = true;
      if (objectUrl) URL.revokeObjectURL(objectUrl);
    };
  }, [po, kind, template, templates, templateId]);

  const docNumber = kind === 'so' ? po.soNumber : po.poNumber;
  const filename = `${docNumber || (kind === 'so' ? 'Sales-Order' : 'Purchase-Order')}.pdf`;

  return (
    <div
      style={{
        position: 'fixed', inset: 0, background: 'rgba(0,0,0,0.55)', zIndex: 3000,
        display: 'flex', alignItems: 'center', justifyContent: 'center',
      }}
    >
      <div style={{ background: '#fff', width: '92%', maxWidth: '1000px', height: '92vh', borderRadius: '8px', display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
        <div style={{ display: 'flex', alignItems: 'center', gap: '12px', padding: '10px 16px', borderBottom: '1px solid #ddd', background: '#f8f9fa', flexWrap: 'wrap' }}>
          <b style={{ color: '#000' }}>📄 {docNumber || 'Pratinjau'}</b>

          {!template && (
            <label style={{ fontSize: '13px', color: '#333' }}>
              Template:{' '}
              <select value={templateId} onChange={(e) => setTemplateId(e.target.value)} style={{ padding: '5px' }}>
                {templates.length === 0 && <option value="">Template standar (bawaan)</option>}
                {templates.map((t) => (
                  <option key={t.id} value={t.id}>
                    {t.name}{t.isDefault ? ' (default)' : ''}
                  </option>
                ))}
              </select>
            </label>
          )}

          <div style={{ marginLeft: 'auto', display: 'flex', gap: '8px' }}>
            {url && !error && (
              <a
                href={url}
                download={filename}
                style={{ background: '#28a745', color: '#fff', padding: '7px 14px', borderRadius: '4px', textDecoration: 'none', fontWeight: 'bold', fontSize: '13px' }}
              >
                ⬇ Unduh PDF
              </a>
            )}
            <button onClick={onClose} style={{ background: '#6c757d', color: '#fff', border: 'none', padding: '7px 14px', borderRadius: '4px', cursor: 'pointer' }}>
              Tutup
            </button>
          </div>
        </div>

        <div style={{ flex: 1, background: '#525659', position: 'relative' }}>
          {error ? (
            <div style={{ color: '#fff', padding: '30px' }}>Gagal membuat PDF: {error}</div>
          ) : (
            <>
              {url && <iframe title="Pratinjau PDF" src={url} style={{ width: '100%', height: '100%', border: 'none' }} />}
              {busy && (
                <div style={{ position: 'absolute', top: 10, left: 0, right: 0, textAlign: 'center', color: '#fff', fontSize: '13px' }}>
                  Membuat PDF...
                </div>
              )}
            </>
          )}
        </div>
      </div>
    </div>
  );
}
