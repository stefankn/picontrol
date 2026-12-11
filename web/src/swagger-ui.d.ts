// The part of Swagger UI that src/apiDocs.ts uses. swagger-ui-dist ships no
// types.

declare module 'swagger-ui-dist/swagger-ui-es-bundle.js' {
  interface Request {
    url: string;
    method: string;
    headers: Record<string, string>;
    body?: unknown;
  }
  interface Options {
    dom_id: string;
    url: string;
    deepLinking?: boolean;
    requestInterceptor?: (req: Request) => Request;
  }
  export default function SwaggerUI(options: Options): unknown;
}
