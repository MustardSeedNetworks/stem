/**
 * @fileoverview Stem - MEF Test Definitions
 * @description Help content for Metro Ethernet Forum service tests.
 */

import type { TestHelp } from '../types';

export const mefTests: Record<string, TestHelp> = {
  mef_config: {
    id: 'mef_config',
    name: 'MEF Service Configuration Test',
    standard: 'MEF 14/48',
    category: 'MEF',
    summary: 'Validates carrier ethernet service per MEF standards.',
    techDesc:
      'Steps of 25, 50, 75 and 100 % of the CIR, judged on mean frame delay, frame delay range and frame loss, all round trips. It does not test the EIR, policing, burst sizes or classes of service.',
    laymanDesc: 'Checks that a business ethernet service carries the speed it was sold with.',
    whenNotToUse: 'Services with an EIR or several classes of service',
    parameters: [],
    metrics: [],
    passCriteria: 'Delay, delay range and loss within your limits at every step',
    failMeaning: 'The service missed a limit at or below its CIR',
    examples: [],
    tips: [],
    seeAlso: ['https://www.mef.net/resources/mef-48-service-activation-testing/', 'y1564_config'],
  },

  mef_perf: {
    id: 'mef_perf',
    name: 'MEF Performance Test',
    standard: 'MEF 14/48',
    category: 'MEF',
    summary: 'Extended MEF service quality validation.',
    techDesc: 'Extended duration tests per MEF specifications.',
    laymanDesc: 'Long-running test for carrier service quality.',
    whenNotToUse: 'Quick spot checks',
    parameters: [],
    metrics: [],
    passCriteria: 'Performance within specs',
    failMeaning: 'Service shows instability',
    examples: [],
    tips: [],
    seeAlso: ['https://www.mef.net/resources/mef-48-service-activation-testing/', 'mef_config'],
  },

  mef: {
    id: 'mef',
    name: 'MEF Service Activation Test',
    standard: 'MEF 14/48',
    category: 'MEF',
    summary: 'Complete MEF service validation.',
    techDesc: 'Complete MEF validation sequence.',
    laymanDesc: 'Every MEF test in one run.',
    whenNotToUse: 'Troubleshooting',
    parameters: [],
    metrics: [],
    passCriteria: 'All MEF tests pass',
    failMeaning: 'The service missed a limit',
    examples: [],
    tips: [],
    seeAlso: [
      'https://www.mef.net/resources/mef-48-service-activation-testing/',
      'mef_config',
      'mef_perf',
    ],
  },
};
