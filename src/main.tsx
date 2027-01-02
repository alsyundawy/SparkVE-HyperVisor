import { createRoot } from 'react-dom/client';
import '@fortawesome/fontawesome-free/css/all.min.css';
import App from './App.tsx';
import { ErrorBoundary } from './components/ErrorBoundary.tsx';
import './index.css';

// Activate non-render-blocking Google Fonts stylesheet without inline onload (CSP script-src 'self').
for (const link of document.querySelectorAll<HTMLLinkElement>('link[data-deferred-style="true"]')) {
  if (link.sheet) {
    link.media = 'all';
  } else {
    link.addEventListener(
      'load',
      () => {
        link.media = 'all';
      },
      { once: true },
    );
  }
}

createRoot(document.getElementById('root')!).render(
  <ErrorBoundary>
    <App />
  </ErrorBoundary>,
);
