import React, { useRef, useState, useEffect, useCallback } from 'react';

/**
 * Isi System Taskbar: daftar jendela yang di-minimize.
 * - Banyak item  -> bisa digeser kanan/kiri (scrollbar tipis, roda mouse/trackpad, tombol ‹ ›)
 * - Item baru yang di-minimize otomatis digulir ke tampilan
 */
export default function MinimizedTaskbar({ tabs, onRestore }) {
  const ref = useRef(null);
  const prevCount = useRef(tabs.length);
  const [canLeft, setCanLeft] = useState(false);
  const [canRight, setCanRight] = useState(false);

  const update = useCallback(() => {
    const el = ref.current;
    if (!el) return;
    setCanLeft(el.scrollLeft > 1);
    setCanRight(el.scrollLeft + el.clientWidth < el.scrollWidth - 1);
  }, []);

  useEffect(() => {
    const el = ref.current;
    if (!el) return undefined;
    update();
    el.addEventListener('scroll', update, { passive: true });
    window.addEventListener('resize', update);
    const ro = typeof ResizeObserver !== 'undefined' ? new ResizeObserver(update) : null;
    if (ro) ro.observe(el);
    return () => {
      el.removeEventListener('scroll', update);
      window.removeEventListener('resize', update);
      if (ro) ro.disconnect();
    };
  }, [update, tabs.length]);

  // item baru di-minimize -> gulir ke ujung kanan agar langsung terlihat
  useEffect(() => {
    const el = ref.current;
    if (el && tabs.length > prevCount.current) el.scrollTo({ left: el.scrollWidth, behavior: 'smooth' });
    prevCount.current = tabs.length;
    update();
  }, [tabs.length, update]);

  const scrollByDir = (dir) => {
    const el = ref.current;
    if (el) el.scrollBy({ left: dir * Math.max(160, el.clientWidth * 0.6), behavior: 'smooth' });
  };
  // roda mouse vertikal -> geser horizontal
  const onWheel = (e) => {
    const el = ref.current;
    if (el && Math.abs(e.deltaY) > Math.abs(e.deltaX)) el.scrollLeft += e.deltaY;
  };

  const arrow = (label, dir, enabled) => (
    <button
      type="button"
      aria-label={dir < 0 ? 'Geser ke kiri' : 'Geser ke kanan'}
      onClick={() => scrollByDir(dir)}
      disabled={!enabled}
      style={{
        flex: '0 0 auto', width: '24px', height: '24px', lineHeight: '20px', padding: 0,
        background: '#2b2b40', color: '#fff', border: '1px solid #3f3f5f', borderRadius: '4px',
        cursor: enabled ? 'pointer' : 'default', fontSize: '16px',
        visibility: canLeft || canRight ? 'visible' : 'hidden', opacity: enabled ? 1 : 0.35,
      }}
    >
      {label}
    </button>
  );

  return (
    <div style={{ display: 'flex', alignItems: 'center', gap: '6px', flex: 1, minWidth: 0 }} data-testid="taskbar-strip">
      <style>{`
        .tb-scroll { scrollbar-width: thin; scrollbar-color: #4a4a6a transparent; }
        .tb-scroll::-webkit-scrollbar { height: 5px; }
        .tb-scroll::-webkit-scrollbar-thumb { background: #4a4a6a; border-radius: 3px; }
        .tb-scroll::-webkit-scrollbar-track { background: transparent; }
      `}</style>

      {arrow('‹', -1, canLeft)}

      <div
        ref={ref}
        className="tb-scroll"
        onWheel={onWheel}
        style={{ flex: 1, minWidth: 0, display: 'flex', alignItems: 'center', gap: '8px', overflowX: 'auto', overflowY: 'hidden', padding: '2px 0' }}
      >
        {tabs.length === 0 ? (
          <span style={{ fontSize: '12px', color: '#555', whiteSpace: 'nowrap' }}>Tidak ada aplikasi minimised</span>
        ) : (
          tabs.map((tab) => (
            <button
              key={tab.id}
              type="button"
              title={tab.title}
              onClick={() => onRestore(tab.id)}
              style={{
                flex: '0 0 auto', display: 'flex', alignItems: 'center', gap: '8px', maxWidth: '240px',
                padding: '4px 12px', background: '#2b2b40', color: '#ffffff', border: '1px solid #3f3f5f',
                borderRadius: '4px', cursor: 'pointer', fontSize: '12px', whiteSpace: 'nowrap', transition: 'all 0.2s',
              }}
              onMouseEnter={(e) => { e.currentTarget.style.background = '#383854'; }}
              onMouseLeave={(e) => { e.currentTarget.style.background = '#2b2b40'; }}
            >
              <span style={{ overflow: 'hidden', textOverflow: 'ellipsis' }}>{tab.title}</span>
              <span style={{ fontSize: '10px', color: '#4caf50', flex: '0 0 auto' }}>▲ Restore</span>
            </button>
          ))
        )}
      </div>

      {arrow('›', 1, canRight)}

      {tabs.length > 0 && (
        <span style={{ flex: '0 0 auto', fontSize: '11px', color: '#aaa', whiteSpace: 'nowrap' }}>{tabs.length} jendela</span>
      )}
    </div>
  );
}
