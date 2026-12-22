/**
 * i18n.parity.test.ts — locks en/es locale parity in CI with the fleet's gate
 * (ui-shared describeI18nParity): the same namespace files and key paths in
 * both languages, every declared namespace covered, and the do-not-translate
 * terms below kept verbatim in es. The files come from the locale directories,
 * never a hand list: a hand list once skipped `pages` (#1252).
 *
 * Product/module names like Stem / NIAC / Measure / Benchmark are NOT
 * enforced: they collide with common English verbs ("Measure round-trip
 * delay") and are left to translator discipline and code review.
 */

import { describeI18nParity } from '@mustardseednetworks/ui-shared/test/i18nParity';
import { namespaces } from './index';

const glob = {
  en: import.meta.glob('../../../internal/i18n/locales/en/*.json', {
    eager: true,
    import: 'default',
  }),
  es: import.meta.glob('../../../internal/i18n/locales/es/*.json', {
    eager: true,
    import: 'default',
  }),
};

/**
 * Standard terms that must NEVER be translated. Acronyms / RFC numbers /
 * protocol names / metric names / units. Product/module names are excluded
 * (see file header).
 */
const DNT_TERMS = [
  // Standards
  'RFC 2544',
  'Y.1564',
  'Y.1731',
  'RFC 2889',
  'RFC 6349',
  'MEF',
  'TSN',
  // Protocols & acronyms
  'ARP',
  'DHCP',
  'DNS',
  'BGP',
  'OSPF',
  'SNMP',
  'VLAN',
  'WebSocket',
  // Metrics, abbreviations, units
  'SNR',
  'FLR',
  'FDV',
  'CIR',
  'EIR',
  'Mbps',
  'dBm',
  'jitter',
  'throughput',
  'latency',
];

describeI18nParity({
  reference: glob.en,
  translations: { es: glob.es },
  namespaces,
  doNotTranslate: DNT_TERMS,
});
