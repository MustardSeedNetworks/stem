/** The way test frames take through this computer, in one short text. */
import type { TFunction } from 'i18next';
import type { PacketPath } from '../types/api';

export function packetPathText(t: TFunction<'common'>, path: PacketPath): string {
  if (path.path !== 'xdp') {
    return t(`reflector.packetPath.path.${path.path}`);
  }
  const attach = t(`reflector.packetPath.attach.${path.xdpAttach ?? 'generic'}`);
  // An in-kernel reply binds no AF_XDP socket, so zero-copy or copy does not apply.
  let mode = path.zeroCopy ? t('reflector.packetPath.zeroCopy') : t('reflector.packetPath.copy');
  if (path.inKernelReflect) {
    mode = t('reflector.packetPath.inKernel');
  }
  return `${t('reflector.packetPath.path.xdp')} (${attach}, ${mode})`;
}
