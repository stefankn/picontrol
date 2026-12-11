// The API docs page (api-docs.html): Swagger UI showing
// internal/web/openapi.yaml as picontrol serves it (D15).

import SwaggerUI from 'swagger-ui-dist/swagger-ui-es-bundle.js';
import 'swagger-ui-dist/swagger-ui.css';

// Swagger UI has a dark theme for html.dark-mode but nothing that sets the
// class from the system setting; follow it, as the main UI does.
const dark = matchMedia('(prefers-color-scheme: dark)');
const applyTheme = () => document.documentElement.classList.toggle('dark-mode', dark.matches);
applyTheme();
dark.addEventListener('change', applyTheme);

SwaggerUI({
  dom_id: '#swagger-ui',
  url: 'api/openapi.yaml',
  deepLinking: true,
  // The D6 guard wants a JSON content type on every write, even with no
  // body (POST /api/system/…); Swagger UI sends none without a body.
  requestInterceptor: (req) => {
    if (req.method !== 'GET' && !req.headers['Content-Type']) {
      req.headers['Content-Type'] = 'application/json';
    }
    return req;
  },
});
