/** The link that tests go out on; undefined while its speed is unknown. */
import { createContext, useContext } from 'react';
import type { TestLink } from '../lib/linkLimits';

export const LinkSpeedContext = createContext<TestLink | undefined>(undefined);

export const useTestLink = (): TestLink | undefined => useContext(LinkSpeedContext);
