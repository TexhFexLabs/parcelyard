// How parcelyard.dev is served: npx cf deploy dist
export default {
  worker: {
    name: 'parcelyard-website',
    compatibilityDate: '2026-12-01',
    assets: { htmlHandling: 'force-trailing-slash', notFoundHandling: '404-page' },
    domains: ['parcelyard.dev'],
    workersDev: false,
    previewUrls: false,
    observability: { enabled: false },
  },
};
