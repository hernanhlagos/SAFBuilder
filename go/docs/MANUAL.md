# Manual de usuario de SAFBuilder

SAFBuilder convierte una planilla CSV de metadatos y una carpeta de archivos
(PDF, imágenes, etc.) en un paquete **Simple Archive Format (SAF)**, el
formato que DSpace usa para importar ítems en lote.

Este manual cubre la aplicación de escritorio y la herramienta de línea de
comandos de la versión Go, que no necesita tener Java instalado.

> ¿Primera vez? La **[guía paso a paso en PDF](Guia-SAFBuilder-DSpace.pdf)**
> explica en lenguaje simple cómo generar un paquete y cargarlo en DSpace.

## Contenido

1. [Instalación](#1-instalación)
2. [Preparar el CSV](#2-preparar-el-csv)
3. [Usar la aplicación](#3-usar-la-aplicación)
4. [El paquete generado](#4-el-paquete-generado)
5. [Protección de sus archivos](#5-protección-de-sus-archivos)
6. [Línea de comandos](#6-línea-de-comandos)
7. [Solución de problemas](#7-solución-de-problemas)
8. [Preguntas frecuentes](#8-preguntas-frecuentes)

---

## 1. Instalación

Descargue el archivo para su sistema desde la página de *Releases* del
repositorio en GitHub. Cada descarga es un único programa: no hay que instalar
Java ni otras dependencias.

| Sistema | Archivo | Contenido |
|---|---|---|
| macOS (Intel y Apple Silicon) | `SAFBuilder-X.Y.Z-macos-universal.zip` | `SAFBuilder.app` |
| Windows | `SAFBuilder-X.Y.Z-windows-amd64.zip` | `SAFBuilder.exe` |
| Linux | `SAFBuilder-X.Y.Z-linux-amd64.tar.xz` | programa e instalador |
| Línea de comandos | `safbuilder-cli-X.Y.Z-<sistema>-<arquitectura>` | `safbuilder` / `safbuilder.exe` |

### macOS

1. Descomprima el `.zip` y arrastre `SAFBuilder.app` a la carpeta
   *Aplicaciones*.
2. Ábrala con doble clic. La primera vez aparece el aviso *"No se abrió
   SAFBuilder"*, porque la app no está firmada ni notarizada por Apple. Haga
   clic en **Listo** (no en "Mover al basurero").
3. Abra **Ajustes del Sistema → Privacidad y seguridad**, baje hasta el
   mensaje sobre SAFBuilder y haga clic en **Abrir igualmente**. Confirme con
   su contraseña si se la pide. Este paso solo se hace una vez.

   También puede quitar la marca de cuarentena desde la Terminal:

   ```bash
   xattr -dr com.apple.quarantine /Applications/SAFBuilder.app
   ```

   El aviso solo aparece con la app descargada de internet. Una app compilada
   en el mismo Mac no lo muestra.

### Windows

1. Descomprima el `.zip` en la carpeta que prefiera, por ejemplo
   `C:\Programas\SAFBuilder`.
2. Abra `SAFBuilder.exe`. Si aparece "Windows protegió su PC", haga clic en
   **Más información → Ejecutar de todas formas**. Solo ocurre la primera vez.

### Linux

```bash
tar xf SAFBuilder-X.Y.Z-linux-amd64.tar.xz
sudo make install
```

`make install` agrega SAFBuilder al menú de aplicaciones. Para que los
botones de carpeta usen el diálogo de su escritorio necesita `zenity` (GNOME)
o `kdialog` (KDE); la mayoría de las distribuciones ya los incluye. Sin
ellos, SAFBuilder usa su propio diálogo.

---

## 2. Preparar el CSV

Cada **fila** del CSV es un ítem de DSpace y cada **columna** es un archivo o
un campo de metadatos. La primera fila contiene los nombres de las columnas.

### Ejemplo mínimo

```csv
filename,dc.title,dc.contributor.author,dc.date.issued
tesis-001.pdf,Análisis de suelos en la región del Maule,"Pérez, Ana",2024
tesis-002.pdf,Modelos de lluvia para el Biobío,"Soto, Luis",2023
```

### Columnas reconocidas

Los nombres de columna no distinguen mayúsculas (`filename`, `FILENAME` y
`Filename` son iguales).

| Columna | Qué contiene | Ejemplo de valor |
|---|---|---|
| `filename`, `bitstream` o `bitstreams` | Archivo(s) del ítem, relativos a la carpeta de archivos | `tesis-001.pdf` |
| `filename__<parámetros>` | Archivos con parámetros para todos ellos | columna `filename__bundle:ORIGINAL` |
| `filegroup` o `filegroup__<parámetros>` | Un `.tgz` cuyos archivos se agregan al ítem | `escaneos.tgz` |
| `collection` | Handle(s) de la colección de destino | `123456789/45` |
| `schema.elemento` o `schema.elemento.calificador` | Metadato | columna `dc.description.abstract` |
| `...[idioma]` | Metadato con idioma | columna `dc.title[es]` |

Cualquier otra columna (por ejemplo `notas` o `Título`) **se ignora**. La
validación avisa cuáles se ignorarán.

### Varios valores en una celda

Separe los valores con `||` (dos barras verticales):

| filename | dc.subject |
|---|---|
| `tesis.pdf\|\|anexo.pdf` | `Suelos\|\|Agricultura\|\|Maule` |

Ese ítem tendrá dos archivos y tres materias.

### Parámetros de los archivos

Los parámetros se agregan con `__` (dos guiones bajos) y van al archivo
`contents` del paquete, separados del nombre por tabulaciones. Se pueden poner en la celda, para un archivo, o en el
nombre de la columna, para todos los archivos de esa columna:

| Columna | Celda | Resultado en `contents` |
|---|---|---|
| `filename` | `tesis.pdf__description:Texto completo` | `tesis.pdf  description:Texto completo` |
| `filename__bundle:ORIGINAL` | `tesis.pdf` | `tesis.pdf  bundle:ORIGINAL` |
| `filename__bundle:ORIGINAL` | `tesis.pdf__primary:true` | `tesis.pdf  primary:true  bundle:ORIGINAL` |

### Metadatos fuera de Dublin Core

Las columnas con otro esquema, como `local.nota` o `thesis.degree.name`, se
escriben en un archivo aparte (`metadata_local.xml`,
`metadata_thesis.xml`). El esquema debe existir en su DSpace.

### Guardar el CSV en UTF-8

DSpace necesita UTF-8 para que las tildes y la ñ no se corrompan. SAFBuilder
rechaza cualquier otra codificación.

- **Excel:** *Archivo → Guardar como* y elija **CSV UTF-8 (delimitado por
  comas)**. El formato "CSV (delimitado por comas)" a secas **no** es UTF-8.
- **LibreOffice Calc:** *Archivo → Guardar como*, tipo *Texto CSV*, marque
  *Editar configuración de filtros* y elija el juego de caracteres
  **Unicode (UTF-8)**.
- **Google Sheets:** *Archivo → Descargar → Valores separados por comas*.
  Ya es UTF-8.

---

## 3. Usar la aplicación

### La ventana principal

![Ventana principal al abrir SAFBuilder](img/01-inicio.png)

| Zona | Para qué sirve |
|---|---|
| **Archivo CSV** | La planilla de metadatos. Es lo único obligatorio. |
| **Resumen** (bajo el CSV) | De dónde se toman los archivos y qué carpeta se creará. |
| **Validar** | Vuelve a revisar todo. |
| **Opciones** (plegable) | Carpeta de archivos, carpeta destino, nombre de salida y ZIP. |
| **Estado** | Resultado de la validación, en un recuadro de color. |
| **Zona de arrastre / Vista previa del CSV** | Al inicio invita a arrastrar o seleccionar el CSV; luego muestra la planilla fila por fila. |
| **Detalles del proceso** (plegable) | El registro de lo que hace SAFBuilder al generar. Se abre solo si hay advertencias o errores. |
| **GENERAR PAQUETE SAF** | Se habilita solo cuando no hay errores. |

### Paso 1: elegir el CSV

Tiene dos formas:

- Haga clic en **Seleccionar archivo…** (o en el botón de carpeta junto a
  **Archivo CSV**). Se abre el diálogo de su sistema (Finder en macOS, el
  Explorador en Windows).
- **Arrastre** el archivo `.csv` sobre la ventana.

En la mayoría de los casos no hace falta nada más: los archivos se buscan en
la carpeta del CSV y el paquete se crea ahí mismo. La línea de resumen bajo
el CSV lo confirma, por ejemplo:

```
Archivos: misma carpeta del CSV
Se creará: /Repositorio/Tesis2024/SimpleArchiveFormat y SimpleArchiveFormat.zip
```

### Opciones (opcional)

Haga clic en **Opciones** para cambiar los valores por defecto:

| Opción | Por defecto |
|---|---|
| **Carpeta archivos** | Dónde están los PDF y demás archivos. La carpeta del CSV. |
| **Carpeta destino** | Dónde se crea el paquete. La carpeta del CSV. |
| **Nombre salida** | Nombre de la carpeta del paquete. `SimpleArchiveFormat`. |
| **Crear también un ZIP** | Además de la carpeta, genera `<nombre>.zip`, listo para subir. Activado. |

El resumen se actualiza mientras escribe:

![Opciones abiertas, con otra carpeta destino y otro nombre](img/10-opciones.png)

Si hay un problema en alguna opción (una carpeta que no existe, un nombre no
válido, un destino ocupado por otra carpeta), la sección se abre sola para
que lo vea.

La aplicación recuerda el último CSV, las carpetas y la opción ZIP para la
próxima vez.

### Paso 2: revisar la validación

SAFBuilder valida automáticamente al elegir el CSV, cada vez que cambia un
campo y cada vez que vuelve a la ventana desde otro programa. El color del
recuadro de estado indica qué hacer:

| Color | Significado | ¿Se puede generar? |
|---|---|---|
| Verde ✓ | Todo correcto | Sí |
| Naranja ⚠ | Hay advertencias que conviene revisar | Sí |
| Rojo ✗ | Hay un error que impide generar | No |

**Todo correcto.** La planilla es UTF-8, tiene columna de archivos, columnas
de metadatos que DSpace reconoce, fechas en formato `AAAA-MM-DD` y todos los
archivos referenciados existen:

![CSV válido, estado en verde](img/02-csv-valido.png)

**Con advertencias.** Se puede generar, pero revise el aviso. En este ejemplo
faltan tres PDF (esos ítems se crearán sin archivo), la columna `notas` se
ignorará porque no es un metadato y las fechas están escritas como
`12/14/1819`:

![CSV con advertencias, estado en naranja](img/03-advertencias.png)

#### Celdas marcadas en la vista previa

La vista previa marca dónde está cada problema:

- **Fondo rojo:** la celda tiene un error que impide generar.
- **Fondo ámbar:** la celda o el encabezado tiene una advertencia.
- **✗ o ⚠ junto al número de fila:** esa fila tiene al menos un error o una
  advertencia (útil cuando la celda marcada queda fuera de la vista).
- **Texto gris:** columnas que se ignorarán y filas vacías que se omitirán.

Haga clic en cualquier celda para ver, bajo la tabla, su contenido completo
y el problema encontrado. Un clic en el número de fila resume todos los
problemas de esa fila:

![Celda marcada: falta Ohio.pdf](img/11-celda-marcada.png)

Qué se revisa en cada lugar:

| Dónde | Qué se marca |
|---|---|
| Encabezado | Términos `dc.*` que DSpace no trae por defecto (`dc.titel`, `dc.date.issud`, `dc.coverage` sin calificador), códigos de idioma inválidos (`dc.title[español]`), encabezados repetidos y columnas que se ignorarán. |
| Columna de archivos | Archivos que no están en la carpeta (si hay uno con nombre parecido, lo sugiere: «¿Quiso decir CM46176_OPT.PDF?»), el mismo archivo dos veces en una celda o en dos filas, y rutas que salen de la carpeta (`../`). |
| `dc.title` | Filas sin título. Si falta la columna completa, lo avisa el recuadro de estado: los ítems aparecerían como «Sin título» en DSpace. |
| `dc.date.*` | Fechas que no están en formato `AAAA-MM-DD` (también se aceptan `AAAA` y `AAAA-MM`). DSpace no puede ordenar ni filtrar por ellas. |
| Cualquier metadato | Valores que exporta la planilla cuando no hay dato o hay un error de fórmula: `#N/A`, `#REF!`, `None`, `NULL`… |
| `dc.subject`, `dc.contributor`, `dc.creator`, `dc.language` | Un `;` en una celda sin `\|\|`: probablemente eran varios valores. |
| Fila completa | Filas vacías. |

Si su repositorio tiene campos propios registrados en DSpace, la advertencia
sobre un término `dc.*` desconocido se puede ignorar. Los esquemas que no son
`dc` (por ejemplo `dcterms.*` o `local.*`) no se revisan.

**Error: no se encontró ningún archivo.** Si faltan *todos* los archivos del
CSV, casi seguro la carpeta es otra. SAFBuilder no deja generar (el paquete
quedaría vacío), abre las opciones y marca en rojo cada archivo, sugiriendo
el nombre parecido si lo hay. Copie los archivos a la carpeta o indique la
correcta en **Carpeta archivos**:

![Ningún archivo encontrado](img/12-error-sin-archivos.png)

Lo mismo pasa si el CSV no tiene ninguna columna de metadatos (`dc.title`,
`dc.date.issued`…): los ítems quedarían sin datos.

**Error: el CSV no es UTF-8.** El botón de generar queda deshabilitado. Vuelva
a guardar el archivo como se explica en
[Guardar el CSV en UTF-8](#guardar-el-csv-en-utf-8) y presione **Validar**:

![CSV en ISO-8859-1, estado en rojo](img/04-error-utf8.png)

**Error: nombre de salida no válido.** El nombre debe ser un nombre de
carpeta simple, sin `/`, `\` ni `..`. Las opciones se abren solas y el
resumen deja de mostrar qué se creará. Ver
[Protección de sus archivos](#5-protección-de-sus-archivos):

![Nombre de salida no válido](img/05-nombre-invalido.png)

Si corrige algo fuera de SAFBuilder (por ejemplo, copia a la carpeta los
archivos que faltaban o vuelve a guardar el CSV), basta con volver a la
ventana: se valida de nuevo sola. El botón **Validar** hace lo mismo a
mano.

### Paso 3: generar el paquete

Presione **GENERAR PAQUETE SAF**. Mientras trabaja aparece una barra de
avance, el botón muestra el porcentaje y el formulario queda bloqueado:

![Generando el paquete](img/06-generando.png)

Al terminar aparece un resumen. **Abrir carpeta** muestra el paquete en
Finder o el Explorador:

![Proceso completado](img/07-completado.png)

Si en el destino ya hay un paquete generado antes con el mismo nombre,
SAFBuilder pregunta antes de reemplazarlo:

![Confirmación antes de reemplazar](img/08-confirmar-reemplazo.png)

### Paso 4: revisar los detalles

**Detalles del proceso** registra cada paso. Si todo salió bien queda
cerrado (puede abrirlo con un clic); si hubo advertencias o errores se abre
solo. Las líneas que empiezan con **`[!]`** son advertencias e indican la
fila del CSV. La última línea resume cuántos ítems se generaron y cuántas
advertencias hubo:

![Detalles del proceso con advertencias](img/09-log-advertencias.png)

---

## 4. El paquete generado

Con el nombre de salida por defecto y la opción ZIP, la carpeta destino queda
así:

```
Carpeta destino/
├── SimpleArchiveFormat/
│   ├── item_001/
│   │   ├── dublin_core.xml      metadatos dc.*
│   │   ├── metadata_local.xml   solo si hay columnas local.* (u otro esquema)
│   │   ├── contents             lista de archivos del ítem
│   │   ├── collections          solo si hay columna collection
│   │   └── tesis-001.pdf
│   ├── item_002/
│   └── ...
└── SimpleArchiveFormat.zip
```

`item_NNN` corresponde a la fila NNN del CSV (sin contar la fila de títulos).
Si una fila está vacía o falla, su número no aparece y el resto sigue igual.

Ejemplo de `dublin_core.xml`:

```xml
<?xml version="1.0" encoding="UTF-8"?>
<dublin_core>
  <dcvalue element="title" language="es">Análisis de suelos en la región del Maule</dcvalue>
  <dcvalue element="contributor" qualifier="author">Pérez, Ana</dcvalue>
  <dcvalue element="date" qualifier="issued">2024</dcvalue>

</dublin_core>
```

### Importar en DSpace

Copie la carpeta (o el ZIP) al servidor y use el importador de DSpace. Por
ejemplo:

```bash
[dspace]/bin/dspace import --add --eperson=admin@ejemplo.cl \
  --collection=123456789/45 --source=SimpleArchiveFormat --mapfile=mapfile.txt
```

Revise la documentación de su versión de DSpace: las opciones cambian entre
versiones, y desde la interfaz web también se puede importar el ZIP.

---

## 5. Protección de sus archivos

Antes de escribir, SAFBuilder vacía la carpeta de salida. Para que eso nunca
borre sus archivos:

- **El nombre de salida debe ser un nombre de carpeta simple.** Se rechazan
  `.`, `..`, nombres con `/` o `\`, y los caracteres que Windows no admite
  (`: * ? " < > |`).
- **La carpeta de salida no puede contener el CSV ni la carpeta de
  archivos.** Por ejemplo, no se puede generar el paquete con el mismo nombre
  que la carpeta donde están los PDF.
- **Solo se reemplaza un paquete anterior.** Si la carpeta de salida ya
  existe y contiene algo distinto de carpetas `item_NNN`, SAFBuilder no la
  toca y muestra un error. Elija otro nombre o vacíela usted.
- En la aplicación, **siempre pregunta** antes de reemplazar un paquete
  anterior.

SAFBuilder nunca modifica el CSV ni los archivos originales: solo los copia.

**Planillas de otras personas.** Un CSV o un `.tgz` recibido no puede meter
en el paquete otros archivos de su computador ni del servidor DSpace:

- Solo se copian archivos de la carpeta de archivos. Una celda con `..`, una
  ruta completa (`/Users/…`, `C:\…`) o un acceso directo que apunte fuera se
  marca en rojo y no se copia.
- Los saltos de línea y tabuladores dentro de los parámetros de archivo o de
  las colecciones se rechazan: podrían agregar instrucciones al paquete.
- De un `.tgz` solo se extraen nombres de archivo simples, hasta 8 GB por
  archivo comprimido.

---

## 6. Línea de comandos

La herramienta `safbuilder` hace lo mismo que la aplicación, sin ventana. Es
útil en servidores o para automatizar.

```
safbuilder -c <metadatos.csv> [opciones]
```

| Opción | Descripción |
|---|---|
| `-c`, `--csv <ruta>` | CSV de metadatos (obligatorio). |
| `-d`, `--directory <ruta>` | Carpeta de los archivos. Por defecto, la carpeta del CSV. |
| `-D`, `--destination <ruta>` | Carpeta donde se crea el paquete. Por defecto, la carpeta del CSV. |
| `-o`, `--output-name <nombre>` | Nombre de la carpeta del paquete. Por defecto, `SimpleArchiveFormat`. |
| `-z`, `--zip` | Genera también el ZIP. |
| `-m`, `--manifest` | Crea un CSV de ejemplo con los archivos de la carpeta del CSV indicado. |
| `-v`, `--version` | Muestra la versión. |
| `-h`, `--help` | Muestra la ayuda. |

### Ejemplos

Generar un paquete con ZIP en otra carpeta:

```bash
safbuilder -c Revistas/metadatos.csv -D salida -o MiPaquete -z
```

Salida real, con dos PDF faltantes:

```
[  0%] Iniciando procesamiento de metadatos.csv
[  5%] Detectando charset del CSV…
[ 10%] Escaneando archivos en el directorio de entrada…
[ 15%] Preparando directorio de salida: MiPaquete
[ 25%] Procesando ítem 5 de 56
...
[ 75%] Procesando ítem 45 de 56
  [!] Fila 48: archivo no encontrado: Revistas/Texas.pdf
  [!] Fila 49: archivo no encontrado: Revistas/Utah.pdf
[ 85%] Procesando ítem 53 de 56
[ 92%] Generando ZIP…
[100%] Completado — 56 ítems generados

Advertencias (2):
  ⚠ Fila 48: archivo no encontrado: Revistas/Texas.pdf
  ⚠ Fila 49: archivo no encontrado: Revistas/Utah.pdf

Completado: 56 ítems procesados en 80 ms
  SAF: salida/MiPaquete
  ZIP: salida/MiPaquete.zip
```

Crear una planilla de partida a partir de los archivos de una carpeta:

```bash
safbuilder -c /datos/Tesis2024/manifiesto.csv -m
```

Genera `manifiesto.csv` con la columna `filename` completa y las columnas
`dc.title`, `dc.contributor.author`, `dc.date.issued`,
`dc.description.abstract` y `dc.subject` vacías, listas para llenar.

### Códigos de salida

Sirven para scripts:

| Código | Significado |
|---|---|
| `0` | Paquete generado (puede haber advertencias). |
| `1` | Error en los argumentos o la configuración: CSV o carpeta inexistente, nombre de salida no válido, carpeta de salida que contiene el CSV o los archivos. |
| `2` | El proceso empezó y falló: CSV no UTF-8, carpeta de salida existente que no es un paquete SAF, etc. |

Un nombre de salida peligroso se rechaza antes de tocar nada:

```
$ safbuilder -c Revistas/metadatos.csv -o ..
Error en la configuración: nombre de salida no válido: ".."
```

---

## 7. Solución de problemas

| Mensaje | Causa | Qué hacer |
|---|---|---|
| *El archivo NO es UTF-8 (se detectó ISO-8859-1)* | El CSV se guardó con otra codificación. | Guárdelo como UTF-8 ([ver cómo](#guardar-el-csv-en-utf-8)). |
| *Falta la columna obligatoria 'filename' o 'bitstream'* | No hay columna de archivos o tiene otro nombre. | Renombre la columna a `filename`. |
| *N archivos referenciados no están en …* | El nombre en el CSV no coincide con el archivo, o el archivo está en otra carpeta. | Revise mayúsculas, extensión (`.pdf` / `.PDF`) y espacios, o elija la **Carpeta archivos** correcta. |
| *Columnas que se ignorarán: …* | Esas columnas no son `schema.elemento`. | Si son metadatos, renómbrelas (por ejemplo `Título` → `dc.title`). Si no, ignore el aviso. |
| *N filas vacías se omitirán* | Hay filas sin ningún valor, a menudo al final de la planilla. | Puede ignorarlo o borrar esas filas. |
| *La carpeta … ya existe y no es un paquete SAF* | En el destino hay una carpeta con ese nombre y otros archivos. | Elija otro **Nombre salida** o vacíe esa carpeta. |
| *La carpeta de salida … contiene el CSV / la carpeta de archivos* | El paquete reemplazaría la carpeta con sus datos. | Elija otro nombre o destino. |
| *Archivo no referenciado en el CSV: …* | Hay archivos en la carpeta que ninguna fila menciona. | Solo informativo. Revise si falta una fila. |
| *Fila N: el archivo X aparece más de una vez* | El mismo archivo está dos veces en una fila. | Se incluyó una sola vez. Corrija la celda si fue un error. |
| *Fila N: error, el ítem no se generó* | Un problema en esa fila, por ejemplo un `.tgz` dañado. | Lea el detalle, corrija y vuelva a generar. El resto de los ítems sí se generó. |

---

## 8. Preguntas frecuentes

**¿Necesito Java?**
No. Esta versión es un programa nativo.

**¿SAFBuilder modifica mis PDF o mi CSV?**
No. Solo lee el CSV y copia los archivos al paquete.

**¿Puedo tener los PDF en otra carpeta que el CSV?**
Sí: elíjala en **Carpeta archivos** (o use `-d` en la línea de comandos). Los
nombres del CSV pueden incluir subcarpetas, por ejemplo
`2024/tesis-001.pdf`.

**¿Qué pasa si un PDF no existe?**
El ítem se crea igual, sin ese archivo, y queda una advertencia con el número
de fila. La validación los lista antes de generar.

**¿Puedo generar el paquete dos veces?**
Sí. La segunda vez la aplicación pregunta antes de reemplazar el paquete
anterior. La línea de comandos lo reemplaza directamente, pero solo si la
carpeta contiene un paquete SAF.

**¿Por qué una fila del CSV no tiene su `item_NNN`?**
Porque estaba vacía o tuvo un error. **Detalles del proceso** indica qué
pasó con esa fila.

**¿Funciona con planillas grandes?**
Sí. Se probó con 1.500 filas. El tiempo depende sobre todo del tamaño de los
archivos que se copian.

---

*Las capturas de este manual se generan con
`SHOTS=$PWD/docs/img go test ./cmd/safbuilder-gui -run Screenshots -count=1`
desde la carpeta `go/`, así que se pueden actualizar cuando cambie la
interfaz.*
