import type { CapacitorConfig } from '@capacitor/core';

const config: CapacitorConfig = {
  appId: 'in.spicehouse.munimji',
  appName: 'MunimJi',
  webDir: 'dist',
  server: { androidScheme: 'https' },
  android: {
    backgroundColor: '#071022',
    allowMixedContent: false,
  },
};

export default config;
