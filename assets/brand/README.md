# Minka · Identidad visual

Dos trazos de igual peso se turnan por encima y por debajo del cruce. Juntos dibujan el infinito de DevOps. Los escalones en el espacio interior evocan el tejido andino y el trabajo comunitario que da nombre a Minka. El símbolo y las cinco letras son trazados originales. Los SVG no requieren fuentes, imágenes externas ni scripts.

![Minka sobre fondo claro y oscuro, variantes de una tinta, escala de 16 a 128 px e iconos de aplicación](preview.png)

## Elegir el archivo

| Uso | Archivo | Fondo |
|---|---|---|
| Isotipo adaptable | [mark.svg](svg/mark.svg) y [PNG](png) de 16, 32, 48, 96, 128, 180, 192, 256 y 512 px | Transparente |
| Sobre claro | [Isotipo](svg/mark-light.svg) · [MINKA](svg/wordmark-light.svg) · [Conjunto](svg/lockup-light.svg) | Transparente |
| Sobre oscuro | [Isotipo](svg/mark-dark.svg) · [MINKA](svg/wordmark-dark.svg) · [Conjunto](svg/lockup-dark.svg) | Transparente |
| Una tinta | Isotipo [negro](svg/mark-mono-black.svg) o [blanco](svg/mark-mono-white.svg) y conjunto [negro](svg/lockup-mono-black.svg) o [blanco](svg/lockup-mono-white.svg) | Transparente |
| README y otros documentos | [Claro](readme/minka-light.png) · [Oscuro](readme/minka-dark.png) a 988 × 256 px | Transparente |
| Pestaña del navegador | [SVG compacto](favicon.svg) · [ICO](favicon.ico) de 16, 32 y 48 px | Transparente |
| Pantalla de inicio de Apple | [Apple Touch](apple-touch-icon.png) de 180 px | Opaco |
| Instalación PWA | [Iconos normales y adaptables](pwa) de 192 y 512 px · [Manifest de ejemplo](site.webmanifest) | Opaco |

**Escala.** Para 16 y 32 px usar las exportaciones compactas, con el cruce más abierto y un solo escalón por lado. A partir de 48 px usar el trazado completo. Para el conjunto reservar al menos 128 px de ancho. Dejar aire alrededor equivalente a un trazo del símbolo. Conservar proporciones y colores. La prueba de escala de la lámina se aprecia al 100 %.

**Color.** En fondo claro, turquesa `#00AFA2`, índigo `#5A49E7`, violeta `#8B50F4` y letras `#111A34`. En oscuro, `#32E8C4`, `#866CFF`, `#B489FF` y letras `#F3F7FF`. Usar una tinta si el fondo compite con los degradados. Reservar los colores de estado del producto para sus propios indicadores.

## Insertar en el README raíz

```html
<picture>
  <source media="(prefers-color-scheme: dark)" srcset="assets/brand/svg/lockup-dark.svg">
  <img src="assets/brand/svg/lockup-light.svg" alt="Minka" width="247" height="64">
</picture>
```

Si el nombre ya aparece junto a la imagen, usar `alt=""` para evitar una segunda lectura. En clientes sin SVG usar los PNG de `readme/`.

## Integración web opcional

Ejemplo para una aplicación en la raíz que sirva este directorio bajo `/brand/`. Los archivos se entregan como recursos independientes. Este ejemplo no activa una interfaz ni instala la PWA.

```html
<link rel="icon" href="/brand/favicon.ico" sizes="16x16 32x32 48x48">
<link rel="icon" href="/brand/favicon.svg" type="image/svg+xml" sizes="any">
<link rel="apple-touch-icon" href="/brand/apple-touch-icon.png" sizes="180x180">
<link rel="manifest" href="/brand/site.webmanifest">
<meta name="theme-color" content="#0C1428">
```

Servir el manifest como `application/manifest+json`. Las rutas de sus iconos son relativas al manifest. Ajustar `start_url` y `scope` si la aplicación vive en una subruta. Para un icono `any` transparente se puede usar `png/minka-192.png` o `png/minka-512.png`.

Los iconos de aplicación se exportan cuadrados, sin esquinas recortadas. La plataforma aplica su máscara. En la variante `maskable` todo el dibujo queda dentro del círculo central de diámetro 80 %. El redondeo de Apple y la máscara circular de la lámina ilustran recortes posibles.
