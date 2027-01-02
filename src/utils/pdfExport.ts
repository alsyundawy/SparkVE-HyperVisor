export interface PdfTableReportOptions {
  title: string;
  subtitle: string;
  filename: string;
  columns: string[];
  rows: Array<Array<string | number>>;
}

export interface SlaPlaneScorecard {
  plane: 'Control Plane' | 'Data Plane';
  status: string;
  uptimePct: number | null;
  probeSampleCount: number | null;
  p50Ms: number | null;
  p95Ms: number | null;
  p99Ms: number | null;
  notes?: string;
}

export interface SlaMaintenanceExclusion {
  id: string;
  scope: string;
  startsAtUtc: string;
  endsAtUtc: string;
  durationMin: number;
  approvalRef?: string;
  excludedFromBudget: boolean;
}

export interface SlaIncidentTimelineEntry {
  id: string;
  plane: 'Control Plane' | 'Data Plane' | 'Both';
  severity: 'info' | 'warning' | 'critical';
  startedAtUtc: string;
  detectedAtUtc?: string | null;
  resolvedAtUtc?: string | null;
  mttdMin?: number | null;
  mttrMin?: number | null;
  summary: string;
}

export interface SlaFingerprintEntry {
  section: string;
  recordCount: number;
  canonicalSha256: string;
}

export interface ExecutiveSlaReportOptions {
  title?: string;
  filename: string;
  clusterName: string;
  hostLabel: string;
  windowLabel: string;
  generatedAtUtc?: string;
  classification?: string;
  targetSloPct: number | null;
  rawUptimePct: number | null;
  slaAdjustedUptimePct: number | null;
  errorBudgetMin: number | null;
  consumedMin: number | null;
  remainingPct: number | null;
  burnRate1h: number | null;
  burnRate6h: number | null;
  alertSeverity?: 'ok' | 'warning' | 'critical';
  scorecards: SlaPlaneScorecard[];
  maintenanceExclusions: SlaMaintenanceExclusion[];
  incidents: SlaIncidentTimelineEntry[];
  extraFingerprints?: SlaFingerprintEntry[];
}

export interface ExecutiveSlaExportResult {
  filename: string;
  canonicalSha256: string;
  fingerprints: SlaFingerprintEntry[];
}

const SYMBOL_REPLACEMENTS: ReadonlyArray<readonly [RegExp, string]> = [
  [/[\u2018\u2019\u201A\u201B]/g, "'"],
  [/[\u201C\u201D\u201E\u201F]/g, '"'],
  [/[\u2013\u2014\u2015\u2212]/g, '-'],
  [/\u2026/g, '...'],
  [/\u2192/g, '->'],
  [/\u2190/g, '<-'],
  [/\u2194/g, '<->'],
  [/\u2265/g, '>='],
  [/\u2264/g, '<='],
  [/\u2260/g, '!='],
  [/\u00D7/g, 'x'],
  [/[\u2022\u00B7]/g, '|'],
  [/\u00A0/g, ' '],
  [/\u2713|\u2714/g, 'OK'],
  [/\u2717|\u2718/g, 'FAIL'],
];

/**
 * Sanitizes text to safe printable Latin-1 for jsPDF's built-in Helvetica font,
 * stripping control characters and mapping unsupported Unicode punctuation.
 */
export function escapePdfText(input: unknown): string {
  if (input === null || input === undefined) {
    return '-';
  }
  let text = String(input);
  // Normalize CRLF/CR and tabs; strip ASCII C0/DEL control bytes below inside the loop.
  text = text.replace(/\r\n?/g, '\n');
  text = text.replace(/\t/g, '  ');

  for (const [pattern, replacement] of SYMBOL_REPLACEMENTS) {
    text = text.replace(pattern, replacement);
  }

  // Keep only printable ASCII (0x20-0x7E), newline (0x0A), and printable Latin-1 (0xA0-0xFF).
  let sanitized = '';
  for (let i = 0; i < text.length; i += 1) {
    const code = text.charCodeAt(i);
    if (
      code === 0x0a ||
      (code >= 0x20 && code <= 0x7e) ||
      (code >= 0xa0 && code <= 0xff)
    ) {
      sanitized += text[i];
    } else if (code < 0x20 || code === 0x7f) {
      // Drop C0/DEL control characters silently.
      continue;
    } else {
      // Skip trailing half of a surrogate pair so one glyph maps to one '?'.
      if (code >= 0xd800 && code <= 0xdbff && i + 1 < text.length) {
        const next = text.charCodeAt(i + 1);
        if (next >= 0xdc00 && next <= 0xdfff) {
          i += 1;
        }
      }
      sanitized += '?';
    }
  }
  return sanitized;
}

function sanitizePdfFilename(filename: string, fallback: string): string {
  const safeBase = filename.replace(/[^a-zA-Z0-9._-]/g, '_').replace(/\.{2,}/g, '.');
  const trimmed = safeBase.replace(/^[._-]+/, '');
  if (!trimmed) return `${fallback}.pdf`;
  return trimmed.toLowerCase().endsWith('.pdf') ? trimmed : `${trimmed}.pdf`;
}

function formatNullableMetric(value: number | null | undefined, suffix: string, digits = 2): string {
  if (typeof value !== 'number' || !Number.isFinite(value)) {
    return 'Insufficient Data';
  }
  return `${value.toFixed(digits)}${suffix}`;
}

function canonicalizeValue(value: unknown): unknown {
  if (Array.isArray(value)) {
    return value.map((item) => canonicalizeValue(item));
  }
  if (value !== null && typeof value === 'object') {
    const record = value as Record<string, unknown>;
    const sorted: Record<string, unknown> = {};
    for (const key of Object.keys(record).sort()) {
      sorted[key] = canonicalizeValue(record[key]);
    }
    return sorted;
  }
  return value;
}

export async function computeCanonicalSha256Hex(payload: unknown): Promise<string> {
  const canonicalJson = JSON.stringify(canonicalizeValue(payload));
  if (typeof globalThis.crypto === 'undefined' || !globalThis.crypto.subtle) {
    return 'unavailable-no-webcrypto';
  }
  const encoder = new TextEncoder();
  const digest = await globalThis.crypto.subtle.digest('SHA-256', encoder.encode(canonicalJson));
  const bytes = new Uint8Array(digest);
  let hex = '';
  for (const byte of bytes) {
    hex += byte.toString(16).padStart(2, '0');
  }
  return hex;
}

function stampFooters(
  doc: import('jspdf').jsPDF,
  leftText: string,
  generatedAt: string,
): void {
  const pageCount = doc.getNumberOfPages();
  const pageWidth = doc.internal.pageSize.getWidth();
  const pageHeight = doc.internal.pageSize.getHeight();

  for (let page = 1; page <= pageCount; page += 1) {
    doc.setPage(page);
    doc.setDrawColor(203, 213, 225);
    doc.setLineWidth(0.5);
    doc.line(40, pageHeight - 30, pageWidth - 40, pageHeight - 30);

    doc.setFontSize(7.5);
    doc.setTextColor(100, 116, 139);
    doc.text(escapePdfText(leftText), 40, pageHeight - 18);
    doc.text(
      escapePdfText(`Generated ${generatedAt} | Page ${page} of ${pageCount}`),
      pageWidth - 40,
      pageHeight - 18,
      { align: 'right' },
    );
  }
}

export async function exportTableToPdf({ title, subtitle, filename, columns, rows }: PdfTableReportOptions): Promise<void> {
  const [{ default: jsPDF }, { default: autoTable }] = await Promise.all([
    import('jspdf'),
    import('jspdf-autotable'),
  ]);
  const doc = new jsPDF({ orientation: 'landscape', unit: 'pt', format: 'a4' });
  const generatedAt = new Date().toISOString().replace('T', ' ').slice(0, 19) + ' UTC';
  const safeTitle = escapePdfText(title);
  const safeSubtitle = escapePdfText(subtitle);
  const safeColumns = columns.map((col) => escapePdfText(col));
  const safeRows = rows.length > 0
    ? rows.map((row) => row.map((cell) => escapePdfText(cell)))
    : [safeColumns.map((_, i) => (i === 0 ? 'No records available' : '-'))];

  doc.setProperties({
    title: `SparkVE-HyperVisor - ${safeTitle}`,
    subject: safeSubtitle,
    creator: 'SparkVE-HyperVisor',
  });

  doc.setFontSize(16);
  doc.setTextColor(15, 23, 42);
  doc.text(`SparkVE-HyperVisor - ${safeTitle}`, 40, 42);

  doc.setFontSize(9.5);
  doc.setTextColor(71, 85, 105);
  doc.text(`${safeSubtitle} | Generated ${generatedAt}`, 40, 60);

  autoTable(doc, {
    startY: 78,
    head: [safeColumns],
    body: safeRows,
    styles: {
      fontSize: 8.5,
      cellPadding: 6,
      textColor: [30, 41, 59],
    },
    headStyles: {
      fillColor: [37, 99, 235],
      textColor: [255, 255, 255],
      fontStyle: 'bold',
    },
    alternateRowStyles: {
      fillColor: [248, 250, 252],
    },
    margin: { left: 40, right: 40, bottom: 42 },
  });

  stampFooters(doc, `SparkVE-HyperVisor | ${safeTitle}`, generatedAt);
  doc.save(sanitizePdfFilename(filename, 'sparkve-report'));
}

function getLastTableEndY(doc: import('jspdf').jsPDF, fallbackY: number): number {
  const maybeDoc = doc as unknown as { lastAutoTable?: { finalY?: number } };
  const finalY = maybeDoc.lastAutoTable?.finalY;
  return typeof finalY === 'number' && Number.isFinite(finalY) ? finalY : fallbackY;
}

/**
 * Generates an executive SLA v2 PDF report containing a cover page, Dual-Plane
 * scorecard, maintenance exclusion schedule, incident timeline, and canonical
 * SHA-256 fingerprint table.
 */
export async function exportExecutiveSlaReportToPdf(
  options: ExecutiveSlaReportOptions,
): Promise<ExecutiveSlaExportResult> {
  const [{ default: jsPDF }, { default: autoTable }] = await Promise.all([
    import('jspdf'),
    import('jspdf-autotable'),
  ]);

  const generatedAt = options.generatedAtUtc ?? `${new Date().toISOString().replace('T', ' ').slice(0, 19)} UTC`;
  const reportTitle = escapePdfText(options.title ?? 'Executive SLA v2 Reliability Report');
  const classification = escapePdfText(options.classification ?? 'Internal Operations - Audit Evidence');
  const clusterName = escapePdfText(options.clusterName);
  const hostLabel = escapePdfText(options.hostLabel);
  const windowLabel = escapePdfText(options.windowLabel);

  const [scorecardSha, maintenanceSha, incidentSha] = await Promise.all([
    computeCanonicalSha256Hex(options.scorecards),
    computeCanonicalSha256Hex(options.maintenanceExclusions),
    computeCanonicalSha256Hex(options.incidents),
  ]);

  const baseFingerprints: SlaFingerprintEntry[] = [
    {
      section: 'Dual-Plane Scorecard',
      recordCount: options.scorecards.length,
      canonicalSha256: scorecardSha,
    },
    {
      section: 'Maintenance Exclusions',
      recordCount: options.maintenanceExclusions.length,
      canonicalSha256: maintenanceSha,
    },
    {
      section: 'Incident Timeline',
      recordCount: options.incidents.length,
      canonicalSha256: incidentSha,
    },
    ...(options.extraFingerprints ?? []),
  ];

  const canonicalSha256 = await computeCanonicalSha256Hex({
    schema: 'sparkve.sla.executive.v2',
    clusterName: options.clusterName,
    hostLabel: options.hostLabel,
    windowLabel: options.windowLabel,
    generatedAt,
    targetSloPct: options.targetSloPct,
    rawUptimePct: options.rawUptimePct,
    slaAdjustedUptimePct: options.slaAdjustedUptimePct,
    errorBudgetMin: options.errorBudgetMin,
    consumedMin: options.consumedMin,
    remainingPct: options.remainingPct,
    burnRate1h: options.burnRate1h,
    burnRate6h: options.burnRate6h,
    fingerprints: baseFingerprints,
  });

  const fingerprints: SlaFingerprintEntry[] = [
    ...baseFingerprints,
    {
      section: 'Executive Report Envelope (v2)',
      recordCount: 1,
      canonicalSha256,
    },
  ];

  const doc = new jsPDF({ orientation: 'landscape', unit: 'pt', format: 'a4' });
  const pageWidth = doc.internal.pageSize.getWidth();
  const pageHeight = doc.internal.pageSize.getHeight();

  doc.setProperties({
    title: `SparkVE-HyperVisor - ${reportTitle}`,
    subject: `Dual-Plane SLA v2 Report (${windowLabel})`,
    author: 'SparkVE-HyperVisor',
    creator: 'SparkVE-HyperVisor SLA Exporter v2',
  });

  // Page 1: Executive Cover
  doc.setFillColor(15, 23, 42);
  doc.rect(0, 0, pageWidth, 168, 'F');
  doc.setFillColor(37, 99, 235);
  doc.rect(0, 168, pageWidth, 6, 'F');

  doc.setFontSize(10);
  doc.setTextColor(147, 197, 253);
  doc.text(escapePdfText(`SPARKVE-HYPERVISOR | SLA REPORT v2 | ${classification.toUpperCase()}`), 40, 48);

  doc.setFontSize(26);
  doc.setTextColor(255, 255, 255);
  doc.text(reportTitle, 40, 96);

  doc.setFontSize(11);
  doc.setTextColor(203, 213, 225);
  doc.text(escapePdfText(`Cluster: ${clusterName} | Host: ${hostLabel} | Window: ${windowLabel}`), 40, 128);
  doc.text(escapePdfText(`Alert Severity: ${(options.alertSeverity ?? 'ok').toUpperCase()} | Generated: ${generatedAt}`), 40, 146);

  const summaryItems: Array<[string, string]> = [
    ['Target SLO', formatNullableMetric(options.targetSloPct, '%', 3)],
    ['Raw Uptime', formatNullableMetric(options.rawUptimePct, '%', 4)],
    ['SLA-Adjusted Uptime', formatNullableMetric(options.slaAdjustedUptimePct, '%', 4)],
    ['Error Budget (min)', formatNullableMetric(options.errorBudgetMin, ' min', 2)],
    ['Budget Consumed (min)', formatNullableMetric(options.consumedMin, ' min', 2)],
    ['Budget Remaining', formatNullableMetric(options.remainingPct, '%', 2)],
    ['Burn Rate (1h)', formatNullableMetric(options.burnRate1h, 'x', 2)],
    ['Burn Rate (6h)', formatNullableMetric(options.burnRate6h, 'x', 2)],
  ];

  const cardCols = 4;
  const cardGap = 14;
  const cardW = (pageWidth - 80 - cardGap * (cardCols - 1)) / cardCols;
  const cardH = 68;
  summaryItems.forEach(([label, val], idx) => {
    const col = idx % cardCols;
    const row = Math.floor(idx / cardCols);
    const x = 40 + col * (cardW + cardGap);
    const y = 204 + row * (cardH + 14);
    doc.setFillColor(248, 250, 252);
    doc.setDrawColor(203, 213, 225);
    doc.roundedRect(x, y, cardW, cardH, 6, 6, 'FD');

    doc.setFontSize(8.5);
    doc.setTextColor(71, 85, 105);
    doc.text(escapePdfText(label.toUpperCase()), x + 12, y + 22);

    doc.setFontSize(13.5);
    doc.setTextColor(15, 23, 42);
    doc.text(escapePdfText(val), x + 12, y + 48);
  });

  doc.setFillColor(241, 245, 249);
  doc.setDrawColor(203, 213, 225);
  doc.roundedRect(40, 372, pageWidth - 80, 74, 6, 6, 'FD');
  doc.setFontSize(9);
  doc.setTextColor(51, 65, 85);
  doc.text('CANONICAL REPORT FINGERPRINT (SHA-256)', 54, 396);
  doc.setFontSize(9.5);
  doc.setTextColor(15, 23, 42);
  doc.text(escapePdfText(canonicalSha256), 54, 418);
  doc.setFontSize(8);
  doc.setTextColor(100, 116, 139);
  doc.text(
    'Missing probe, incident, or latency metrics are reported honestly as Insufficient Data instead of synthetic zeros.',
    54,
    435,
  );

  doc.setFontSize(8.5);
  doc.setTextColor(71, 85, 105);
  doc.text(
    escapePdfText(`Contents: 1. Dual-Plane Scorecard (${options.scorecards.length}) | 2. Maintenance Exclusions (${options.maintenanceExclusions.length}) | 3. Incident Timeline (${options.incidents.length}) | 4. SHA-256 Integrity Ledger (${fingerprints.length})`),
    40,
    Math.min(pageHeight - 54, 480),
  );

  // Page 2: Dual-Plane Scorecard + Maintenance Exclusion Windows
  doc.addPage();
  doc.setFontSize(14);
  doc.setTextColor(15, 23, 42);
  doc.text('1. Dual-Plane SLA Scorecard', 40, 44);
  doc.setFontSize(9);
  doc.setTextColor(71, 85, 105);
  doc.text('Control Plane (API, scheduler, quorum) evaluated independently from Data Plane (guest I/O, bridges, storage paths).', 40, 60);

  autoTable(doc, {
    startY: 74,
    head: [['Plane', 'Status', 'Uptime (%)', 'Samples', 'P50 (ms)', 'P95 (ms)', 'P99 (ms)', 'Notes']],
    body: options.scorecards.length > 0
      ? options.scorecards.map((s) => [
          escapePdfText(s.plane),
          escapePdfText(s.status),
          formatNullableMetric(s.uptimePct, '%', 4),
          s.probeSampleCount !== null && Number.isFinite(s.probeSampleCount)
            ? String(s.probeSampleCount)
            : 'Insufficient Data',
          formatNullableMetric(s.p50Ms, ' ms', 1),
          formatNullableMetric(s.p95Ms, ' ms', 1),
          formatNullableMetric(s.p99Ms, ' ms', 1),
          escapePdfText(s.notes ?? '-'),
        ])
      : [['No plane scorecard records supplied', '-', '-', '-', '-', '-', '-', '-']],
    styles: { fontSize: 8.5, cellPadding: 6, textColor: [30, 41, 59] },
    headStyles: { fillColor: [37, 99, 235], textColor: [255, 255, 255], fontStyle: 'bold' },
    alternateRowStyles: { fillColor: [248, 250, 252] },
    margin: { left: 40, right: 40, bottom: 42 },
  });

  const afterScorecardY = getLastTableEndY(doc, 160) + 32;
  doc.setFontSize(14);
  doc.setTextColor(15, 23, 42);
  doc.text('2. Maintenance Window Exclusions', 40, afterScorecardY);
  doc.setFontSize(9);
  doc.setTextColor(71, 85, 105);
  doc.text('Approved maintenance windows deducted when calculating SLA-Adjusted Uptime and error budget burn.', 40, afterScorecardY + 16);

  autoTable(doc, {
    startY: afterScorecardY + 28,
    head: [['Window ID', 'Scope', 'Start (UTC)', 'End (UTC)', 'Duration (min)', 'Approval Ref', 'Budget Excluded']],
    body: options.maintenanceExclusions.length > 0
      ? options.maintenanceExclusions.map((w) => [
          escapePdfText(w.id),
          escapePdfText(w.scope),
          escapePdfText(w.startsAtUtc),
          escapePdfText(w.endsAtUtc),
          String(Number.isFinite(w.durationMin) ? w.durationMin : 0),
          escapePdfText(w.approvalRef ?? '-'),
          w.excludedFromBudget ? 'Yes' : 'No',
        ])
      : [['No approved maintenance exclusions in reporting window', '-', '-', '-', '-', '-', '-']],
    styles: { fontSize: 8.2, cellPadding: 5.5, textColor: [30, 41, 59] },
    headStyles: { fillColor: [15, 118, 110], textColor: [255, 255, 255], fontStyle: 'bold' },
    alternateRowStyles: { fillColor: [248, 250, 252] },
    margin: { left: 40, right: 40, bottom: 42 },
  });

  // Page 3: Incident Timeline + Canonical SHA-256 Fingerprints
  doc.addPage();
  doc.setFontSize(14);
  doc.setTextColor(15, 23, 42);
  doc.text('3. Incident Timeline', 40, 44);
  doc.setFontSize(9);
  doc.setTextColor(71, 85, 105);
  doc.text('Recorded availability and degradation incidents with observed MTTD and MTTR intervals.', 40, 60);

  autoTable(doc, {
    startY: 74,
    head: [['Incident ID', 'Plane', 'Severity', 'Started (UTC)', 'Detected (UTC)', 'Resolved (UTC)', 'MTTD', 'MTTR', 'Summary']],
    body: options.incidents.length > 0
      ? options.incidents.map((inc) => [
          escapePdfText(inc.id),
          escapePdfText(inc.plane),
          escapePdfText(inc.severity.toUpperCase()),
          escapePdfText(inc.startedAtUtc),
          escapePdfText(inc.detectedAtUtc ?? '-'),
          escapePdfText(inc.resolvedAtUtc ?? 'Open'),
          formatNullableMetric(inc.mttdMin, 'm', 1),
          formatNullableMetric(inc.mttrMin, 'm', 1),
          escapePdfText(inc.summary),
        ])
      : [['No incidents recorded in reporting window', '-', '-', '-', '-', '-', '-', '-', '-']],
    styles: { fontSize: 7.8, cellPadding: 5, textColor: [30, 41, 59] },
    headStyles: { fillColor: [190, 24, 93], textColor: [255, 255, 255], fontStyle: 'bold' },
    alternateRowStyles: { fillColor: [248, 250, 252] },
    margin: { left: 40, right: 40, bottom: 42 },
  });

  const afterIncidentsY = getLastTableEndY(doc, 180) + 32;
  doc.setFontSize(14);
  doc.setTextColor(15, 23, 42);
  doc.text('4. Canonical SHA-256 Integrity Ledger', 40, afterIncidentsY);
  doc.setFontSize(9);
  doc.setTextColor(71, 85, 105);
  doc.text('Deterministic SHA-256 digests computed over sorted-key canonical JSON serializations of each report section.', 40, afterIncidentsY + 16);

  autoTable(doc, {
    startY: afterIncidentsY + 28,
    head: [['Section / Artifact', 'Records', 'Canonical SHA-256 Digest']],
    body: fingerprints.map((fp) => [
      escapePdfText(fp.section),
      String(fp.recordCount),
      escapePdfText(fp.canonicalSha256),
    ]),
    styles: { fontSize: 8, cellPadding: 5.5, textColor: [30, 41, 59], font: 'courier' },
    headStyles: { fillColor: [30, 41, 59], textColor: [255, 255, 255], fontStyle: 'bold', font: 'helvetica' },
    columnStyles: {
      0: { font: 'helvetica', cellWidth: 200 },
      1: { font: 'courier', halign: 'right', cellWidth: 64 },
      2: { font: 'courier' },
    },
    alternateRowStyles: { fillColor: [248, 250, 252] },
    margin: { left: 40, right: 40, bottom: 42 },
  });

  const safeFilename = sanitizePdfFilename(options.filename, 'sparkve-sla-v2-report');
  const shortHash = canonicalSha256.length >= 16 ? canonicalSha256.slice(0, 16) : canonicalSha256;
  stampFooters(doc, `SparkVE-HyperVisor SLA v2 | SHA-256 ${shortHash}`, generatedAt);
  doc.save(safeFilename);

  return {
    filename: safeFilename,
    canonicalSha256,
    fingerprints,
  };
}
