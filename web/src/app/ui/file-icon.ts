import { StoredFile } from '../core/api';
import { IconName } from './icon';

export function fileIcon(f: Pick<StoredFile, 'preview'>): IconName {
  switch (f.preview) {
    case 'image':
    case 'video':
    case 'audio':
      return f.preview;
    case 'text':
    case 'pdf':
      return 'text';
    default:
      return 'file';
  }
}
