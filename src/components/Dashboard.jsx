import React, { useState, useEffect } from 'react';
import { signOut } from 'firebase/auth';
import { auth } from '../firebase';
import { api } from '../api';
import ProductModule from '../modules/ProductModule';
import ProductTypeModule from '../modules/ProductTypeModule';
import PurchaseOrderModule from '../modules/PurchaseOrderModule';
import PurchaseRequisitionModule from '../modules/procurement/PurchaseRequisitionModule';
import RfqModule from '../modules/procurement/RfqModule';
import SupplierModule from '../modules/procurement/SupplierModule';
import GoodsReceiptModule from '../modules/procurement/GoodsReceiptModule';
import PurchaseInvoiceModule from '../modules/procurement/PurchaseInvoiceModule';
import ProcApprovalModule from '../modules/procurement/ProcApprovalModule';
import ProcSetupModule from '../modules/procurement/ProcSetupModule';
import ShipmentPlanningModule from '../modules/logistics/ShipmentPlanningModule';
import TransportModule from '../modules/logistics/TransportModule';
import FleetModule from '../modules/logistics/FleetModule';
import ShipmentTrackingModule from '../modules/logistics/ShipmentTrackingModule';
import ForecastModule from '../modules/logistics/ForecastModule';
import LeadTimeModule from '../modules/logistics/LeadTimeModule';
import SupplyChainMonitorModule from '../modules/logistics/SupplyChainMonitorModule';
import WarehouseModule from '../modules/inventory/WarehouseModule';
import StockMovementModule from '../modules/inventory/StockMovementModule';
import TransferModule from '../modules/inventory/TransferModule';
import StockCountModule from '../modules/inventory/StockCountModule';
import ValuationModule from '../modules/inventory/ValuationModule';
import LotSerialModule from '../modules/inventory/LotSerialModule';
import ReorderModule from '../modules/inventory/ReorderModule';
import BomModule from '../modules/manufacturing/BomModule';
import MrpModule from '../modules/manufacturing/MrpModule';
import PlanningModule from '../modules/manufacturing/PlanningModule';
import OrdersModule from '../modules/manufacturing/OrdersModule';
import WorkCenterModule from '../modules/manufacturing/WorkCenterModule';
import QualityModule from '../modules/manufacturing/QualityModule';
import CostingModule from '../modules/manufacturing/CostingModule';
import GlModule from '../modules/finance/GlModule';
import AparModule from '../modules/finance/AparModule';
import CashModule from '../modules/finance/CashModule';
import BudgetModule from '../modules/finance/BudgetModule';
import TaxModule from '../modules/finance/TaxModule';
import AssetsModule from '../modules/finance/AssetsModule';
import ClosingModule from '../modules/finance/ClosingModule';
import DocTemplateModule from '../modules/DocTemplateModule';
import CustomerModule from '../modules/sales/CustomerModule';
import QuotationModule from '../modules/sales/QuotationModule';
import SalesOrderModule from '../modules/sales/SalesOrderModule';
import PricingModule from '../modules/sales/PricingModule';
import DeliveryModule from '../modules/sales/DeliveryModule';
import SalesInvoiceModule from '../modules/sales/SalesInvoiceModule';
import ReturnModule from '../modules/sales/ReturnModule';
import ReportModule from '../modules/sales/ReportModule';
import LeadModule from '../modules/crm/LeadModule';
import ContactModule from '../modules/crm/ContactModule';
import PipelineModule from '../modules/crm/PipelineModule';
import TicketModule from '../modules/crm/TicketModule';
import CampaignModule from '../modules/crm/CampaignModule';
import RetentionModule from '../modules/crm/RetentionModule';
import ProjectModule from '../modules/pm/ProjectModule';
import TaskModule from '../modules/pm/TaskModule';
import ResourceModule from '../modules/pm/ResourceModule';
import ProjectBudgetModule from '../modules/pm/BudgetModule';
import CostModule from '../modules/pm/CostModule';
import ProgressModule from '../modules/pm/ProgressModule';
import ProfitModule from '../modules/pm/ProfitModule';
import KpiDashboardModule from '../modules/bi/KpiDashboardModule';
import { OpsReportsModule, SalesInvReportsModule, FinanceReportsModule, AnalyticsModule, BudgetActualModule } from '../modules/bi/ReportModules';
import ExportModule from '../modules/bi/ExportModule';
import PayrollModule from '../modules/PayrollModule';
import CashAdvanceModule from '../modules/CashAdvanceModule';
import LeaveModule from '../modules/LeaveModule';
import EmployeeModule from '../modules/EmployeeModule';
import ManpowerRequestModule from '../modules/ManpowerRequestModule';
import RecruitmentModule from '../modules/RecruitmentModule';
import OnboardingModule from '../modules/OnboardingModule';
import AttendanceModule from '../modules/AttendanceModule';
import AttendanceManageModule from '../modules/AttendanceManageModule';
import PayslipModule from '../modules/PayslipModule';
import DashboardCharts from './DashboardCharts';
import UserRegistrationModule from '../modules/UserRegistrationModule';
import RolesModule from '../modules/RolesModule';
import UserManagementModule from '../modules/UserManagementModule';
import EditProfileModule from '../modules/EditProfileModule'; // Impor modul Edit Profil

// Katalog menu. Menu mana yang tampil ditentukan oleh server (daftar `menus` dari /api/me),
// yang diatur Super Admin lewat modul Roles. Id di sini harus sama dengan id di backend (permissions.go).
const MENU = [
  {
    key: 'sales', title: '🛒 Sales & Distribution',
    items: [
      { id: 'customers', title: '🤝 Customer Management', label: 'Customer Management' },
      { id: 'sd-quotations', title: '📨 Quotation', label: 'Quotation' },
      { id: 'sales-orders', title: '🛒 Sales Order', label: 'Sales Order' },
      { id: 'sd-pricing', title: '🏷️ Pricing & Discount', label: 'Pricing & Discount' },
      { id: 'sd-delivery', title: '🚚 Delivery Order', label: 'Delivery Order' },
      { id: 'sd-invoices', title: '🧮 Sales Invoice', label: 'Sales Invoice' },
      { id: 'sd-returns', title: '↩️ Return & Credit Note', label: 'Return & Credit Note' },
      { id: 'sd-reports', title: '📈 Sales Performance Report', label: 'Sales Performance Report' },
      { id: 'so-templates', title: '📑 Template Report SO', label: 'Template Report SO' },
    ],
  },
  {
    key: 'crm', title: '🤝 CRM',
    items: [
      { id: 'crm-leads', title: '🎯 Lead & Prospect', label: 'Lead & Prospect' },
      { id: 'crm-contacts', title: '💬 Customer Contact History', label: 'Customer Contact History' },
      { id: 'crm-pipeline', title: '📊 Sales Pipeline', label: 'Sales Pipeline' },
      { id: 'crm-tickets', title: '🎧 Customer Service & Complaint', label: 'Customer Service & Complaint' },
      { id: 'crm-campaigns', title: '📣 Campaign Management', label: 'Campaign Management' },
      { id: 'crm-retention', title: '🔄 Customer Retention', label: 'Customer Retention' },
    ],
  },
  {
    key: 'pm', title: '📐 Project Management',
    items: [
      { id: 'pm-projects', title: '🗂️ Project Planning', label: 'Project Planning' },
      { id: 'pm-tasks', title: '✅ Task & Milestone', label: 'Task & Milestone' },
      { id: 'pm-resources', title: '👷 Resource Allocation', label: 'Resource Allocation' },
      { id: 'pm-budget', title: '💰 Project Budgeting', label: 'Project Budgeting' },
      { id: 'pm-costs', title: '📉 Cost Tracking', label: 'Cost Tracking' },
      { id: 'pm-progress', title: '📡 Progress Monitoring', label: 'Progress Monitoring' },
      { id: 'pm-profit', title: '📊 Project Profitability', label: 'Project Profitability' },
    ],
  },
  {
    key: 'bi', title: '📈 Reporting & BI',
    items: [
      { id: 'bi-dashboard', title: '🎯 Dashboard KPI', label: 'Dashboard KPI' },
      { id: 'bi-ops', title: '🧾 Operational Reports', label: 'Operational Reports' },
      { id: 'bi-finance', title: '🏦 Financial Reports', label: 'Financial Reports' },
      { id: 'bi-sales-inv', title: '📦 Sales & Inventory Reports', label: 'Sales & Inventory Reports' },
      { id: 'bi-analytics', title: '🔬 Data Analytics', label: 'Data Analytics' },
      { id: 'bi-budget', title: '⚖️ Budget vs Actual', label: 'Budget vs Actual' },
      { id: 'bi-export', title: '📤 Export & Scheduled Reports', label: 'Export & Scheduled Reports' },
    ],
  },
  {
    key: 'procurement', title: '🧾 Procurement & Purchasing',
    items: [
      { id: 'proc-requisitions', title: '📝 Purchase Requisition', label: 'Purchase Requisition' },
      { id: 'proc-rfq', title: '📨 RFQ & Penawaran', label: 'RFQ & Penawaran' },
      { id: 'proc-suppliers', title: '🏭 Master Supplier', label: 'Master Supplier' },
      { id: 'purchase-orders', title: '🧾 Purchase Order', label: 'Purchase Order' },
      { id: 'proc-receipts', title: '📥 Goods Receipt', label: 'Goods Receipt' },
      { id: 'proc-invoices', title: '🧮 Purchase Invoice', label: 'Purchase Invoice' },
      { id: 'proc-approvals', title: '✅ Approval & Budget Control', label: 'Approval & Budget Control' },
      { id: 'proc-budget', title: '🛠️ Anggaran & Aturan Approval', label: 'Anggaran & Aturan Approval' },
      { id: 'po-templates', title: '📑 Template Report PO', label: 'Template Report PO' },
    ],
  },
  {
    key: 'logistics', title: '🚚 Logistics & Supply Chain',
    items: [
      { id: 'log-shipments', title: '🚚 Shipment & Delivery Planning', label: 'Shipment & Delivery Planning' },
      { id: 'log-transport', title: '🛣️ Transportation Management', label: 'Transportation Management' },
      { id: 'log-fleet', title: '🚛 Fleet Management', label: 'Fleet Management' },
      { id: 'log-tracking', title: '📍 Shipment Tracking', label: 'Shipment Tracking' },
      { id: 'log-forecast', title: '📈 Demand Forecasting', label: 'Demand Forecasting' },
      { id: 'log-leadtime', title: '⏱️ Supplier Lead Time', label: 'Supplier Lead Time' },
      { id: 'log-monitor', title: '🛰️ Supply Chain Monitoring', label: 'Supply Chain Monitoring' },
    ],
  },
  {
    key: 'inventory', title: '📦 Inventory & Warehouse',
    items: [
      { id: 'products', title: '📦 Products (Master Barang)', label: 'Products (Master Barang)' },
      { id: 'product-type', title: '🏷️ Products Type', label: 'Products Type' },
      { id: 'inv-warehouse', title: '🏬 Warehouse & Bin Location', label: 'Warehouse & Bin Location' },
      { id: 'inv-stock', title: '📦 Stock In / Stock Out', label: 'Stock In / Stock Out' },
      { id: 'inv-transfer', title: '🔁 Stock Transfer Antar-Gudang', label: 'Stock Transfer Antar-Gudang' },
      { id: 'inv-count', title: '🧮 Stock Opname', label: 'Stock Opname' },
      { id: 'inv-valuation', title: '💰 Inventory Valuation', label: 'Inventory Valuation' },
      { id: 'inv-lots', title: '🏷️ Lot/Batch & Serial Number', label: 'Lot/Batch & Serial Number' },
      { id: 'inv-reorder', title: '🔔 Reorder Point & Replenishment', label: 'Reorder Point & Replenishment' },
    ],
  },
  {
    key: 'manufacturing', title: '🏭 Manufacturing & Production',
    items: [
      { id: 'mfg-bom', title: '🧩 Bill of Materials (BOM)', label: 'Bill of Materials (BOM)' },
      { id: 'mfg-mrp', title: '📐 Material Requirements Planning', label: 'Material Requirements Planning (MRP)' },
      { id: 'mfg-planning', title: '🗓️ Production Planning', label: 'Production Planning' },
      { id: 'mfg-orders', title: '🏭 Work Order & Production Order', label: 'Work Order & Production Order' },
      { id: 'mfg-workcenter', title: '⚙️ Work Center Management', label: 'Work Center Management' },
      { id: 'mfg-quality', title: '✅ Quality Control', label: 'Quality Control' },
      { id: 'mfg-costing', title: '💰 Production Costing & Scrap', label: 'Production Costing & Scrap' },
    ],
  },
  {
    key: 'finance', title: '💼 Finance & Accounting',
    items: [
      { id: 'fin-gl', title: '📒 General Ledger (GL)', label: 'General Ledger (GL)' },
      { id: 'fin-apar', title: '🧾 Accounts Payable & Receivable', label: 'Accounts Payable & Receivable' },
      { id: 'fin-cash', title: '🏦 Cash & Bank Management', label: 'Cash & Bank Management' },
      { id: 'fin-budget', title: '📊 Budgeting & Financial Reporting', label: 'Budgeting & Financial Reporting' },
      { id: 'fin-tax', title: '🧮 Tax Management', label: 'Tax Management' },
      { id: 'fin-assets', title: '🏗️ Asset Management & Depreciation', label: 'Asset Management & Depreciation' },
      { id: 'fin-closing', title: '🔒 Financial Closing & Reconciliation', label: 'Financial Closing & Reconciliation' },
    ],
  },
  {
    key: 'hr',
    title: '👥 HR & Payroll',
    items: [
      { id: 'employees', title: '👥 Master Karyawan', label: 'Master Karyawan & Organisasi' },
      { id: 'manpower-requests', title: '📝 Permintaan Tenaga Kerja', label: 'Permintaan Tenaga Kerja' },
      { id: 'recruitment', title: '🎯 Recruitment', label: 'Lowongan & Pipeline Kandidat' },
      { id: 'onboarding', title: '🚀 Onboarding', label: 'Onboarding' },
      { id: 'attendance', title: '🕒 Absensi Saya', label: 'Absensi Saya' },
      { id: 'attendance-manage', title: '📊 Kelola Kehadiran', label: 'Kelola Kehadiran & Shift' },
      { id: 'leave', title: '🏖️ Cuti', label: 'Cuti' },
      { id: 'payroll', title: '💵 Payroll', label: 'Payroll Periode' },
      { id: 'payslips', title: '📄 Slip Gaji Saya', label: 'Slip Gaji Saya' },
      { id: 'cash-advances', title: '💸 Kas Bon', label: 'Kas Bon (Piutang)' },
    ],
  },
  {
    key: 'users', title: '👤 User Management',
    items: [
      { id: 'users', title: '👥 Users', label: 'Users' },
      { id: 'user-registrations', title: '📝 User Registration', label: 'User Registration' },
      { id: 'roles', title: '🔐 Roles', label: 'Roles' },
    ],
  },
];

const normalizeRole = (r) => String(r || '').trim().toLowerCase().replace(/[\s-]+/g, '_');

const card = (node) => (
  <div style={{ background: '#ffffff', padding: '20px', borderRadius: '8px', boxShadow: '0 2px 4px rgba(0,0,0,0.05)' }}>{node}</div>
);

export default function Dashboard() {
  const [openTabs, setOpenTabs] = useState([
    { id: 'dashboard', title: '📊 Dashboard', component: 'dashboard', isMinimized: false, isMaximized: false }
  ]);
  const [activeTab, setActiveTab] = useState('dashboard');
  
  const [openGroups, setOpenGroups] = useState({}); // grup menu yang dibuka (default: semua tertutup)
  const [role, setRole] = useState(null); // role pemanggil (dari /api/me)
  const [menus, setMenus] = useState([]); // id menu yang boleh diakses role ini
  const [pending, setPending] = useState(0); // jumlah pendaftar menunggu (khusus super_admin)
  const [accountStatus, setAccountStatus] = useState('active'); // active | pending | rejected | inactive
  const [roleState, setRoleState] = useState({ status: 'loading', message: '' }); // loading | ok | norole | error

  // silent=true: muat ulang tanpa menampilkan "Memuat menu..." (mis. setelah menyetujui pendaftar)
  const loadRole = (silent = false) => {
    if (!silent) setRoleState({ status: 'loading', message: '' });
    api.get('/me')
      .then((me) => {
        const r = normalizeRole(me.role_name);
        setRole(r);
        setMenus(Array.isArray(me.menus) ? me.menus : []);
        setPending(Number(me.pending_registrations) || 0);
        const st = me.status || 'active';
        setAccountStatus(st);
        setRoleState({ status: st !== 'active' ? 'blocked' : r ? 'ok' : 'norole', message: '' });
      })
      .catch((e) => {
        console.error('Gagal memuat profil:', e);
        const unreachable = /failed to fetch|networkerror|load failed/i.test(e.message || '');
        setRoleState({
          status: 'error',
          message: unreachable
            ? 'Tidak dapat terhubung ke backend. Pastikan server Go berjalan (go run ./cmd/server di folder backend), lalu coba lagi.'
            : e.message,
        });
      });
  };

  useEffect(() => {
    loadRole();
    // eslint-disable-next-line react-hooks/exhaustive-deps
  }, []);

  // State untuk mengontrol dropdown profil
  const [isProfileDropdownOpen, setIsProfileDropdownOpen] = useState(false);
  
  const currentUser = auth.currentUser;

  const handleLogout = () => {
    signOut(auth).catch((error) => console.error("Gagal logout:", error));
  };

  const getGreeting = () => {
    const hour = new Date().getHours();
    if (hour >= 4 && hour < 11) return 'Selamat Pagi';
    else if (hour >= 11 && hour < 15) return 'Selamat Siang';
    else if (hour >= 15 && hour < 18) return 'Selamat Sore';
    else return 'Selamat Malam';
  };

  const openMenuTab = (id, title, component) => {
    api.post('/activity', { menu: title }).catch(() => {});
    const existingTab = openTabs.find(tab => tab.id === id);
    if (!existingTab) {
      setOpenTabs([...openTabs, { id, title, component, isMinimized: false, isMaximized: false }]);
    } else {
      setOpenTabs(openTabs.map(tab => tab.id === id ? { ...tab, isMinimized: false } : tab));
    }
    setActiveTab(id);
    setIsProfileDropdownOpen(false); // Tutup dropdown setelah item diklik
  };

  const closeTab = (e, id) => {
    e.stopPropagation();
    const newTabs = openTabs.filter(tab => tab.id !== id);
    setOpenTabs(newTabs);

    if (activeTab === id) {
      const remainingVisibleTabs = newTabs.filter(tab => !tab.isMinimized);
      if (remainingVisibleTabs.length > 0) {
        setActiveTab(remainingVisibleTabs[remainingVisibleTabs.length - 1].id);
      } else if (newTabs.length > 0) {
        setActiveTab(newTabs[newTabs.length - 1].id);
      }
    }
  };

  const minimizeTab = (e, id) => {
    e.stopPropagation();
    const updatedTabs = openTabs.map(tab => 
      tab.id === id ? { ...tab, isMinimized: true, isMaximized: false } : tab
    );
    setOpenTabs(updatedTabs);

    const visibleTabs = updatedTabs.filter(tab => !tab.isMinimized);
    if (visibleTabs.length > 0) {
      setActiveTab(visibleTabs[visibleTabs.length - 1].id);
    }
  };

  const toggleMaximize = (e, id) => {
    e.stopPropagation();
    setOpenTabs(openTabs.map(tab => 
      tab.id === id ? { ...tab, isMaximized: !tab.isMaximized, isMinimized: false } : tab
    ));
    setActiveTab(id);
  };

  const restoreFromFooter = (id) => {
    setOpenTabs(openTabs.map(tab => 
      tab.id === id ? { ...tab, isMinimized: false } : tab
    ));
    setActiveTab(id);
  };

  const renderTabContent = (componentType) => {
    switch (componentType) {
      case 'dashboard':
        return (
          <>
          <div style={{ background: '#ffffff', padding: '40px', borderRadius: '8px', boxShadow: '0 2px 4px rgba(0,0,0,0.05)' }}>
            <p style={{ color: '#666', fontSize: '16px', marginBottom: '8px' }}>
              {getGreeting()}! {currentUser ? currentUser.email : ''}
            </p>
            <h1 style={{ fontSize: '32px', color: '#d32f2f', margin: '0 0 12px 0' }}>
              Welcome to ERP System
            </h1>
            <p style={{ color: '#888', fontSize: '16px' }}>
              Pilih menu di sebelah kiri atau klik item di footer untuk mengaktifkan kembali jendela.
            </p>
          </div>
          <DashboardCharts menus={menus} active={activeTab === 'dashboard'} />
          </>
        );
      case 'products':
        return card(<ProductModule />);
      case 'product-type':
        return card(<ProductTypeModule />);
      case 'customers':
        return card(<CustomerModule role={role} />);
      case 'sd-quotations':
        return card(<QuotationModule role={role} />);
      case 'sales-orders':
        return card(<SalesOrderModule role={role} />);
      case 'sd-pricing':
        return card(<PricingModule role={role} />);
      case 'sd-delivery':
        return card(<DeliveryModule role={role} />);
      case 'sd-invoices':
        return card(<SalesInvoiceModule role={role} />);
      case 'sd-returns':
        return card(<ReturnModule role={role} />);
      case 'sd-reports':
        return card(<ReportModule role={role} />);
      case 'crm-leads':
        return card(<LeadModule />);
      case 'crm-contacts':
        return card(<ContactModule role={role} />);
      case 'crm-pipeline':
        return card(<PipelineModule role={role} />);
      case 'crm-tickets':
        return card(<TicketModule />);
      case 'crm-campaigns':
        return card(<CampaignModule role={role} />);
      case 'crm-retention':
        return card(<RetentionModule />);
      case 'pm-projects':
        return card(<ProjectModule role={role} />);
      case 'pm-tasks':
        return card(<TaskModule role={role} />);
      case 'pm-resources':
        return card(<ResourceModule role={role} />);
      case 'pm-budget':
        return card(<ProjectBudgetModule role={role} />);
      case 'pm-costs':
        return card(<CostModule role={role} />);
      case 'pm-progress':
        return card(<ProgressModule role={role} />);
      case 'pm-profit':
        return card(<ProfitModule />);
      case 'bi-dashboard':
        return card(<KpiDashboardModule role={role} />);
      case 'bi-ops':
        return card(<OpsReportsModule />);
      case 'bi-finance':
        return card(<FinanceReportsModule role={role} />);
      case 'bi-sales-inv':
        return card(<SalesInvReportsModule />);
      case 'bi-analytics':
        return card(<AnalyticsModule role={role} />);
      case 'bi-budget':
        return card(<BudgetActualModule role={role} />);
      case 'bi-export':
        return card(<ExportModule role={role} />);
      case 'so-templates':
        return card(<DocTemplateModule kind="so" />);
      case 'proc-requisitions':
        return card(<PurchaseRequisitionModule role={role} menus={menus} />);
      case 'proc-rfq':
        return card(<RfqModule role={role} />);
      case 'proc-suppliers':
        return card(<SupplierModule role={role} />);
      case 'purchase-orders':
        return card(<PurchaseOrderModule role={role} menus={menus} />);
      case 'proc-receipts':
        return card(<GoodsReceiptModule role={role} />);
      case 'proc-invoices':
        return card(<PurchaseInvoiceModule role={role} />);
      case 'proc-approvals':
        return card(<ProcApprovalModule />);
      case 'proc-budget':
        return card(<ProcSetupModule role={role} />);
      case 'log-shipments':
        return card(<ShipmentPlanningModule role={role} menus={menus} />);
      case 'log-transport':
        return card(<TransportModule />);
      case 'log-fleet':
        return card(<FleetModule />);
      case 'log-tracking':
        return card(<ShipmentTrackingModule />);
      case 'log-forecast':
        return card(<ForecastModule role={role} />);
      case 'log-leadtime':
        return card(<LeadTimeModule />);
      case 'log-monitor':
        return card(<SupplyChainMonitorModule />);
      case 'inv-warehouse':
        return card(<WarehouseModule role={role} />);
      case 'inv-stock':
        return card(<StockMovementModule role={role} menus={menus} />);
      case 'inv-transfer':
        return card(<TransferModule role={role} />);
      case 'inv-count':
        return card(<StockCountModule role={role} />);
      case 'inv-valuation':
        return card(<ValuationModule role={role} />);
      case 'inv-lots':
        return card(<LotSerialModule />);
      case 'inv-reorder':
        return card(<ReorderModule role={role} />);
      case 'mfg-bom':
        return card(<BomModule role={role} />);
      case 'mfg-mrp':
        return card(<MrpModule role={role} />);
      case 'mfg-planning':
        return card(<PlanningModule role={role} />);
      case 'mfg-orders':
        return card(<OrdersModule role={role} />);
      case 'mfg-workcenter':
        return card(<WorkCenterModule role={role} />);
      case 'mfg-quality':
        return card(<QualityModule role={role} />);
      case 'mfg-costing':
        return card(<CostingModule role={role} />);
      case 'fin-gl':
        return card(<GlModule role={role} />);
      case 'fin-apar':
        return card(<AparModule role={role} />);
      case 'fin-cash':
        return card(<CashModule role={role} />);
      case 'fin-budget':
        return card(<BudgetModule role={role} />);
      case 'fin-tax':
        return card(<TaxModule role={role} />);
      case 'fin-assets':
        return card(<AssetsModule role={role} />);
      case 'fin-closing':
        return card(<ClosingModule role={role} />);
      case 'po-templates':
        return card(<DocTemplateModule kind="po" />);
      case 'payroll':
        return card(<PayrollModule role={role} />);
      case 'payslips':
        return card(<PayslipModule />);
      case 'employees':
        return card(<EmployeeModule role={role} />);
      case 'manpower-requests':
        return card(<ManpowerRequestModule role={role} />);
      case 'recruitment':
        return card(<RecruitmentModule role={role} />);
      case 'onboarding':
        return card(<OnboardingModule role={role} />);
      case 'attendance':
        return card(<AttendanceModule role={role} />);
      case 'attendance-manage':
        return card(<AttendanceManageModule role={role} />);
      case 'cash-advances':
        return card(<CashAdvanceModule role={role} />);
      case 'leave':
        return card(<LeaveModule role={role} />);
      case 'users':
        return <UserManagementModule role={role} />;
      case 'user-registrations':
        return card(<UserRegistrationModule onChanged={() => loadRole(true)} />);
      case 'roles':
        return card(<RolesModule />);
      case 'edit-profile':
        return <EditProfileModule />; // Modul Edit Profil
      default:
        return null;
    }
  };

  const currentActiveTabObj = openTabs.find(tab => tab.id === activeTab);
  const isCurrentMaximized = currentActiveTabObj?.isMaximized;

  // Akun belum aktif: tampilkan layar status (pending / ditolak / dinonaktifkan).
  if (roleState.status === 'blocked') {
    const info = {
      pending: ['⏳ Menunggu persetujuan', 'Pendaftaran Anda sudah diterima. Super Admin perlu menyetujui akun dan menetapkan role Anda sebelum Anda dapat memakai sistem.'],
      rejected: ['⛔ Pendaftaran ditolak', 'Pendaftaran akun Anda tidak disetujui. Hubungi Super Admin bila ini keliru.'],
      inactive: ['🔒 Akun dinonaktifkan', 'Akun Anda telah dinonaktifkan oleh Super Admin. Hubungi Super Admin untuk mengaktifkannya kembali.'],
    }[accountStatus] || ['Akun belum aktif', 'Hubungi Super Admin.'];
    return (
      <div data-testid="account-blocked" style={{ minHeight: '100vh', display: 'flex', alignItems: 'center', justifyContent: 'center', background: '#f4f6f8', fontFamily: 'Arial, sans-serif' }}>
        <div style={{ background: '#fff', padding: '36px 40px', borderRadius: '10px', boxShadow: '0 4px 14px rgba(0,0,0,0.1)', maxWidth: '440px', textAlign: 'center' }}>
          <h2 style={{ marginTop: 0, color: '#333' }}>{info[0]}</h2>
          <p style={{ color: '#666', lineHeight: 1.6 }}>{info[1]}</p>
          <p style={{ color: '#999', fontSize: '13px' }}>{auth.currentUser?.email}</p>
          <div style={{ display: 'flex', gap: '10px', justifyContent: 'center', marginTop: '18px' }}>
            {accountStatus === 'pending' && (
              <button onClick={() => loadRole()} style={{ padding: '9px 16px', cursor: 'pointer', border: '1px solid #007bff', background: '#fff', color: '#007bff', borderRadius: '4px', fontWeight: 'bold' }}>🔄 Periksa lagi</button>
            )}
            <button onClick={handleLogout} style={{ padding: '9px 16px', cursor: 'pointer', border: 'none', background: '#d32f2f', color: '#fff', borderRadius: '4px', fontWeight: 'bold' }}>Keluar</button>
          </div>
        </div>
      </div>
    );
  }

  const visibleTabs = openTabs.filter(tab => !tab.isMinimized);
  const minimizedTabs = openTabs.filter(tab => tab.isMinimized);

  return (
    <div style={{ display: 'flex', flexDirection: 'column', height: '100vh', fontFamily: 'Arial, sans-serif', background: '#f4f6f8', overflow: 'hidden' }}>
      
      {/* Body Utama */}
      <div style={{ display: 'flex', flex: 1, overflow: 'hidden' }}>
        
        {/* Sidebar Kiri */}
        {!isCurrentMaximized && (
          <div style={{ width: '260px', background: '#ffffff', borderRight: '1px solid #e0e0e0', display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
            <div style={{ display: 'flex', flexDirection: 'column', flex: 1, minHeight: 0 }}>
              <div style={{ padding: '20px', fontSize: '20px', fontWeight: 'bold', color: '#d32f2f', borderBottom: '1px solid #e0e0e0', flexShrink: 0 }}>
                ERP SYSTEM
              </div>

              <ul data-testid="sidebar-menu" style={{ listStyle: 'none', padding: '10px 0', margin: 0, flex: 1, minHeight: 0, overflowY: 'auto' }}>
                <li>
                  <button
                    onClick={() => openMenuTab('dashboard', '📊 Dashboard', 'dashboard')}
                    style={{
                      width: '100%', textAlign: 'left', padding: '12px 20px',
                      background: activeTab === 'dashboard' && !currentActiveTabObj?.isMinimized ? '#ffebee' : 'transparent',
                      color: activeTab === 'dashboard' && !currentActiveTabObj?.isMinimized ? '#d32f2f' : '#333',
                      border: 'none', cursor: 'pointer', fontWeight: 'bold'
                    }}
                  >
                    📊 Dashboard
                  </button>
                </li>

                {roleState.status !== 'ok' && (
                  <li style={{ padding: '12px 20px', fontSize: '12px', lineHeight: 1.5 }} data-testid="role-status">
                    {roleState.status === 'loading' && <span style={{ color: '#888' }}>Memuat menu...</span>}
                    {roleState.status === 'norole' && (
                      <span style={{ color: '#856404' }}>Akun Anda belum memiliki role. Minta super admin menetapkan role di menu Users.</span>
                    )}
                    {roleState.status === 'error' && (
                      <>
                        <div style={{ color: '#d32f2f', marginBottom: '6px' }}>⚠ Menu tidak dapat dimuat: {roleState.message}</div>
                        <button onClick={() => loadRole()} style={{ padding: '5px 10px', cursor: 'pointer', border: '1px solid #d32f2f', background: '#fff', color: '#d32f2f', borderRadius: '4px', fontSize: '12px' }}>
                          🔄 Coba lagi
                        </button>
                      </>
                    )}
                  </li>
                )}

                {MENU.map((group) => {
                  if (roleState.status !== 'ok') return null;
                  const items = group.items.filter((it) => menus.includes(it.id));
                  if (items.length === 0) return null;
                  const open = !!openGroups[group.key];
                  return (
                    <React.Fragment key={group.key}>
                      <li>
                        <button
                          onClick={() => setOpenGroups({ ...openGroups, [group.key]: !open })}
                          style={{
                            width: '100%', display: 'flex', alignItems: 'center', justifyContent: 'space-between',
                            padding: '12px 20px', background: 'transparent', color: '#333',
                            border: 'none', cursor: 'pointer', fontWeight: 'bold', fontSize: '14px'
                          }}
                        >
                          <span>{group.title}{group.key === 'users' && pending > 0 ? <span title="Pendaftar menunggu persetujuan" style={{ marginLeft: '8px', background: '#d32f2f', color: '#fff', borderRadius: '10px', padding: '1px 7px', fontSize: '11px' }}>{pending}</span> : null}</span>
                          <span style={{ fontSize: '12px', transform: open ? 'rotate(0deg)' : 'rotate(180deg)' }}>▲</span>
                        </button>
                      </li>
                      {open && items.map((it) => {
                        const active = activeTab === it.id && !currentActiveTabObj?.isMinimized;
                        return (
                          <li key={it.id}>
                            <button
                              onClick={() => openMenuTab(it.id, it.title, it.id)}
                              style={{
                                width: '100%', textAlign: 'left', padding: '10px 20px 10px 40px',
                                background: active ? '#ffebee' : 'transparent',
                                color: active ? '#d32f2f' : '#555',
                                border: 'none', cursor: 'pointer', fontSize: '13px'
                              }}
                            >
                              {it.title}{it.id === 'user-registrations' && pending > 0 ? ` (${pending})` : ''}
                            </button>
                          </li>
                        );
                      })}
                    </React.Fragment>
                  );
                })}
              </ul>
            </div>
          </div>
        )}

        {/* Konten Area Utama */}
        <div style={{ flex: 1, display: 'flex', flexDirection: 'column', overflow: 'hidden' }}>
          
          {/* Top Navbar dengan Dropdown Profil */}
          {!isCurrentMaximized && (
            <div style={{ background: '#ffffff', borderBottom: '1px solid #e0e0e0', position: 'relative' }}>
              <div style={{ height: '50px', display: 'flex', alignItems: 'center', justifyContent: 'flex-end', padding: '0 25px', gap: '15px' }}>
                
                {/* Container Profil */}
                <div style={{ position: 'relative', display: 'flex', alignItems: 'center', gap: '10px' }}>
                  <span style={{ fontSize: '13px', color: '#333', fontWeight: '500' }}>
                    {currentUser ? currentUser.email : 'User'}
                  </span>

                  <div 
                    onClick={() => setIsProfileDropdownOpen(!isProfileDropdownOpen)}
                    style={{ 
                      width: '35px', height: '35px', borderRadius: '50%', backgroundColor: '#e9ecef', 
                      display: 'flex', alignItems: 'center', justifyContent: 'center', cursor: 'pointer',
                      border: '1px solid #ced4da', fontSize: '16px'
                    }}
                  >
                    👤
                  </div>

                  {/* Dropdown Menu Profil & Logout */}
                  {isProfileDropdownOpen && (
                    <div style={{
                      position: 'absolute', top: '45px', right: '0', width: '180px',
                      backgroundColor: '#ffffff', border: '1px solid #dcdcdc', borderRadius: '6px',
                      boxShadow: '0 4px 12px rgba(0,0,0,0.15)', zIndex: 2000, overflow: 'hidden'
                    }}>
                      <div style={{ padding: '10px 15px', borderBottom: '1px solid #eee', background: '#f8f9fa' }}>
                        <div style={{ fontSize: '11px', color: '#666', textTransform: 'uppercase', fontWeight: 'bold' }}>Akun</div>
                      </div>
                      
                      {/* Tombol Edit Profil */}
                      <button 
                        onClick={() => openMenuTab('edit-profile', '👤 Edit Profil', 'edit-profile')}
                        style={{
                          width: '100%', textAlign: 'left', padding: '10px 15px', background: 'transparent',
                          border: 'none', cursor: 'pointer', fontSize: '13px', color: '#333',
                          display: 'flex', alignItems: 'center', gap: '8px', borderBottom: '1px solid #f0f0f0'
                        }}
                        onMouseEnter={(e) => e.target.style.backgroundColor = '#f8f9fa'}
                        onMouseLeave={(e) => e.target.style.backgroundColor = 'transparent'}
                      >
                        👤 Edit Profil
                      </button>

                      {/* Tombol Log Out */}
                      <button 
                        onClick={handleLogout}
                        style={{
                          width: '100%', textAlign: 'left', padding: '10px 15px', background: 'transparent',
                          border: 'none', cursor: 'pointer', fontSize: '13px', color: '#d32f2f', fontWeight: 'bold',
                          display: 'flex', alignItems: 'center', gap: '8px'
                        }}
                        onMouseEnter={(e) => e.target.style.backgroundColor = '#ffebee'}
                        onMouseLeave={(e) => e.target.style.backgroundColor = 'transparent'}
                      >
                        🚪 Log Out
                      </button>
                    </div>
                  )}
                </div>

              </div>

              {/* Tab Bar macOS */}
              <div style={{ display: 'flex', overflowX: 'auto', background: '#f8f9fa', padding: '6px 10px 0 10px', gap: '6px' }}>
                {visibleTabs.map((tab) => {
                  const isActive = activeTab === tab.id;
                  return (
                    <div
                      key={tab.id}
                      onClick={() => setActiveTab(tab.id)}
                      style={{
                        display: 'flex',
                        alignItems: 'center',
                        gap: '10px',
                        padding: '6px 14px',
                        background: isActive ? '#ffffff' : '#e9ecef',
                        borderTop: isActive ? '3px solid #d32f2f' : '3px solid transparent',
                        borderLeft: '1px solid #dcdcdc',
                        borderRight: '1px solid #dcdcdc',
                        borderBottom: isActive ? '1px solid #ffffff' : '1px solid #dcdcdc',
                        borderRadius: '6px 6px 0 0',
                        cursor: 'pointer',
                        fontSize: '12px',
                        fontWeight: isActive ? 'bold' : 'normal',
                        color: isActive ? '#d32f2f' : '#333'
                      }}
                    >
                      <div 
                        style={{ display: 'flex', gap: '6px', alignItems: 'center', marginRight: '4px' }} 
                        onClick={(e) => e.stopPropagation()}
                      >
                        {tab.id !== 'dashboard' && (
                          <button 
                            title="Close" 
                            onClick={(e) => closeTab(e, tab.id)}
                            style={{
                              width: '12px', height: '12px', borderRadius: '50%', background: '#ff5f56',
                              border: '1px solid #e0443e', cursor: 'pointer', display: 'flex', alignItems: 'center',
                              justifyContent: 'center', fontSize: '8px', color: '#4d0000', fontWeight: 'bold', padding: 0
                            }}
                          >
                            ×
                          </button>
                        )}
                        <button 
                          title="Minimize" 
                          onClick={(e) => minimizeTab(e, tab.id)}
                          style={{
                            width: '12px', height: '12px', borderRadius: '50%', background: '#ffbd2e',
                            border: '1px solid #dea123', cursor: 'pointer', display: 'flex', alignItems: 'center',
                            justifyContent: 'center', fontSize: '8px', color: '#6b4f00', fontWeight: 'bold', padding: 0
                          }}
                        >
                          -
                        </button>
                        <button 
                          title={tab.isMaximized ? "Restore" : "Maximize"} 
                          onClick={(e) => toggleMaximize(e, tab.id)}
                          style={{
                            width: '12px', height: '12px', borderRadius: '50%', background: '#27c93f',
                            border: '1px solid #1aab29', cursor: 'pointer', display: 'flex', alignItems: 'center',
                            justifyContent: 'center', fontSize: '7px', color: '#003300', fontWeight: 'bold', padding: 0
                          }}
                        >
                          +
                        </button>
                      </div>

                      <span>{tab.title}</span>
                    </div>
                  );
                })}
              </div>
            </div>
          )}

          {/* Area Render Modul Aktif */}
          <div style={{ flex: 1, padding: '20px', overflowY: 'auto', background: '#f4f6f8' }}>
            {isCurrentMaximized && (
              <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', background: '#ffffff', padding: '10px 20px', marginBottom: '15px', borderRadius: '6px', boxShadow: '0 2px 4px rgba(0,0,0,0.05)' }}>
                <span style={{ fontWeight: 'bold', color: '#d32f2f' }}>{currentActiveTabObj?.title} (Full Window)</span>
                <button 
                  onClick={(e) => toggleMaximize(e, currentActiveTabObj.id)}
                  style={{ padding: '6px 12px', background: '#333', color: '#fff', border: 'none', borderRadius: '4px', cursor: 'pointer', fontSize: '12px' }}
                >
                  🗗 Restore Mode
                </button>
              </div>
            )}

            {visibleTabs.map((tab) => (
              <div key={tab.id} style={{ display: activeTab === tab.id ? 'block' : 'none' }}>
                {renderTabContent(tab.component)}
              </div>
            ))}

            {visibleTabs.length === 0 && (
              <div style={{ textAlign: 'center', marginTop: '50px', color: '#888' }}>
                <p>Semua jendela sedang di-minimize ke Taskbar bawah.</p>
                <p>Klik salah satu item di Footer untuk membukanya kembali.</p>
              </div>
            )}
          </div>

        </div>
      </div>

      {/* FOOTER TASKBAR */}
      <div style={{ 
        height: '40px', 
        background: '#1e1e2d', 
        borderTop: '1px solid #333', 
        display: 'flex', 
        alignItems: 'center', 
        padding: '0 15px', 
        gap: '10px',
        zIndex: 1000 
      }}>
        <div style={{ fontSize: '11px', color: '#888', marginRight: '10px', textTransform: 'uppercase', fontWeight: 'bold' }}>
          System Taskbar:
        </div>

        {minimizedTabs.length === 0 ? (
          <span style={{ fontSize: '12px', color: '#555' }}>Tidak ada aplikasi minimised</span>
        ) : (
          minimizedTabs.map((tab) => (
            <button
              key={tab.id}
              onClick={() => restoreFromFooter(tab.id)}
              style={{
                display: 'flex',
                alignItems: 'center',
                gap: '8px',
                padding: '4px 12px',
                background: '#2b2b40',
                color: '#ffffff',
                border: '1px solid #3f3f5f',
                borderRadius: '4px',
                cursor: 'pointer',
                fontSize: '12px',
                transition: 'all 0.2s'
              }}
              onMouseEnter={(e) => e.target.style.background = '#383854'}
              onMouseLeave={(e) => e.target.style.background = '#2b2b40'}
            >
              <span>{tab.title}</span>
              <span style={{ fontSize: '10px', color: '#4caf50' }}>▲ Restore</span>
            </button>
          ))
        )}
      </div>

    </div>
  );
}