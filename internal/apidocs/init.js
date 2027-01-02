// Arranca Swagger UI con el catálogo de esta API (SPEC 08). Va en un archivo
// aparte porque la CSP de la página no admite scripts en línea.
(function () {
  "use strict";

  var specURL = "/docs/openapi.yaml";

  // El bundle viene del CDN: sin internet, o si su hash no coincide, no existe.
  if (typeof SwaggerUIBundle === "undefined") {
    var link = document.createElement("a");
    link.href = specURL;
    link.textContent = specURL;

    var notice = document.createElement("p");
    notice.append("No se pudo cargar Swagger UI desde el CDN. El catálogo sigue disponible en ", link, ".");
    document.getElementById("swagger-ui").append(notice);
    return;
  }

  SwaggerUIBundle({
    url: specURL,
    dom_id: "#swagger-ui",
    // Sin validador externo: así la dirección del catálogo no sale a internet.
    validatorUrl: null,
    // El token pegado en "Authorize" no se guarda en el navegador.
    persistAuthorization: false,
    // Los parámetros de la dirección no cambian la configuración: un enlace
    // con ?url= no puede cargar otro catálogo en esta página.
    queryConfigEnabled: false,
    deepLinking: true,
    displayRequestDuration: true,
    tryItOutEnabled: false
  });
})();
