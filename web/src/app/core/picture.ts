/** Makes a cover picture small enough for a phone. Drawing it anew also drops the place and camera data. */
export async function shrink(file: File, longest = 1920): Promise<Blob> {
  const picture = await createImageBitmap(file);
  const scale = Math.min(1, longest / Math.max(picture.width, picture.height));
  const canvas = document.createElement('canvas');
  canvas.width = Math.round(picture.width * scale);
  canvas.height = Math.round(picture.height * scale);
  const context = canvas.getContext('2d')!;
  context.imageSmoothingQuality = 'high';
  context.drawImage(picture, 0, 0, canvas.width, canvas.height);
  picture.close();
  // Safari cannot write WebP and falls back to PNG, so ask for JPEG when nothing is transparent anyway.
  const type = file.type === 'image/jpeg' ? 'image/jpeg' : 'image/webp';
  return new Promise((ok, no) => canvas.toBlob((b) => (b ? ok(b) : no(new Error('canvas'))), type, 0.86));
}
