# Métodos de prueba

<!-- Translation of TEST_METHODS.md, sentence by sentence, for reports in Spanish.
     A native speaker has not checked it yet.
     It keeps the English names of the parts, which the report code reads.
     English SHA-256: cc9f912d499646dac137c4721c9a03f56ffbd878cd1253d6a17bad025779efef -->

Qué envía cada prueba de Stem, qué mide y qué significa su resultado. El texto en
inglés, `TEST_METHODS.md`, es el original.

## Lo que todas las pruebas tienen en común

- **Setup.** Un Stem que hace la prueba y un Stem reflector, con un puerto cada
  uno. El reflector devuelve cada trama a quien la envió.
- **Traffic.** UDP sobre IPv4. Ninguna prueba abre una conexión TCP ni envía
  Ethernet OAM.
- **Round trips.** Cada retardo es de ida y vuelta, y cada pérdida puede ocurrir en
  la ida o en la vuelta.
- **Frame size.** Incluye la secuencia de comprobación de trama. El preámbulo y la
  separación, 20 bytes por trama en la línea, se suman aparte.
- **Counting.** Cada trama lleva un número y se cuenta una sola vez, por muchas
  veces que vuelva.
- **Rates.** Una tasa se calcula sobre el tiempo dedicado a enviar.
- **Timing.** El retardo de cada trama que vuelve se mide con el reloj del Stem que
  hace la prueba. El mínimo, la media y el máximo son exactos. Un percentil nunca
  es demasiado bajo, y es demasiado alto en un 0,78 % como máximo.
- **Verdicts.** Aprobado, fallido, sin veredicto o error. Si el equipo que ejecuta
  Stem no puede enviar lo bastante rápido, el resultado lo dice y nunca es un
  aprobado.
- **A busy computer.** Y.1564, MEF, TSN y la comprobación de throughput de la ruta
  no dan por fallido un servicio por algo que pudo causar el propio equipo que
  ejecuta Stem. Tienen en cuenta que lleguen las tramas que envió antes de tiempo,
  las respuestas que descartó su propio socket y el tiempo que las respuestas
  esperaron a ser leídas. Un incumplimiento dentro de ese margen queda sin
  veredicto. Uno mayor es un fallo.

## RFC 2544

### `rfc2544_throughput`

- **Sends:** un flujo por ensayo, a tasas elegidas mediante una búsqueda binaria
  desde la tasa de línea hacia abajo. Un tamaño de trama, o un IMIX: un flujo de
  tamaños intercalados.
- **Measures:** la tasa más alta a la que la pérdida se mantiene dentro del límite.
- **Formula:** tramas enviadas ÷ tiempo de envío, en el mejor ensayo. La pérdida es
  (enviadas − devueltas) ÷ enviadas.
- **Verdict:** se aprueba cuando se encontró una tasa, y falla cuando no se encontró
  ninguna. Queda sin veredicto cuando el equipo no podía enviar más rápido, o cuando
  pudo causar por sí mismo la pérdida a la tasa siguiente, incluidas las
  repeticiones: la tasa es entonces una cota inferior.
- **Not:** una comparación con la tasa que el dispositivo debería alcanzar.
- **Standard:** RFC 2544, sección 26.1, que no admite ninguna pérdida.

### `rfc2544_latency`

- **Sends:** un flujo a la tasa de throughput, que mide primero.
- **Measures:** el retardo de ida y vuelta: mínimo, media, máximo, desviación media
  y percentiles.
- **Formula:** hora de regreso − hora de envío, para cada trama. La desviación media
  es la distancia media a la media.
- **Verdict:** ninguno. RFC 2544 no fija ningún límite.
- **Not:** el retardo en un solo sentido, ni el promedio de 20 tramas marcadas de una
  en una de RFC 2544.
- **Standard:** RFC 2544, sección 26.2.

### `rfc2544_frame_loss`

- **Sends:** un flujo a cada carga, bajando por escalones desde la tasa de línea.
- **Measures:** la pérdida a cada carga, la carga enviada de verdad y qué parte de la
  pérdida pudo causar el propio equipo que ejecuta Stem.
- **Formula:** (enviadas − devueltas) × 100 ÷ enviadas.
- **Verdict:** ninguno. El resultado es una curva.
- **Not:** una búsqueda de la tasa a la que empieza la pérdida; eso es el throughput.
- **Standard:** RFC 2544, sección 26.3.

### `rfc2544_back_to_back`

- **Sends:** ráfagas a la tasa de línea con las separaciones mínimas, de hasta dos
  segundos de tasa de línea, con un descanso después de cada una para que el
  dispositivo pueda vaciar sus búferes.
- **Measures:** la ráfaga más larga que vuelve completa.
- **Formula:** la media, entre los ensayos, de una búsqueda que termina dentro del
  1 %.
- **Verdict:** ninguno. RFC 2544 no fija ningún límite. Queda sin veredicto cuando el
  equipo no pudo enviar a la tasa de línea.
- **Not:** el tamaño de los búferes del dispositivo, que también depende de la rapidez
  con que reenvía.
- **Standard:** RFC 2544, sección 26.4, que recomienda 50 ensayos; el valor
  predeterminado es 3.

### `rfc2544_system_recovery`

- **Sends:** un flujo ininterrumpido: el 110 % del throughput medido, o la tasa de
  línea si es menor, durante 60 segundos, y después la mitad de esa tasa.
- **Measures:** cuánto tiempo sigue el dispositivo perdiendo tramas después de que
  baja la tasa.
- **Formula:** hora de envío de la última trama perdida − el instante en que bajó la
  tasa, promediado entre los ensayos. Su precisión es de una separación entre tramas,
  que el resultado indica, por lo que una recuperación más corta aparece como
  aproximadamente 0.
- **Verdict:** ninguno. RFC 2544 no fija ningún límite.
- **Not:** significativa para un dispositivo que reenvía a la tasa de línea: un solo
  puerto no puede sobrecargarlo, y el resultado lo dice.
- **Standard:** RFC 2544, sección 26.5.

### `rfc2544_reset`

- **Sends:** un flujo ininterrumpido al throughput medido, durante cinco minutos como
  máximo, mientras usted reinicia el dispositivo.
- **Measures:** cuánto tiempo se detuvo el reenvío.
- **Formula:** el tiempo más largo entre las horas de envío de dos tramas que
  volvieron, con otras perdidas entre ellas.
- **Verdict:** ninguno. RFC 2544 no fija ningún límite. Una interrupción de menos de
  100 ms se informa, pero no se considera un reinicio.
- **Not:** un reinicio: Stem no reinicia el dispositivo.
- **Standard:** RFC 2544, sección 26.6.

## RFC 2889

### `rfc2889_forwarding`

- **Sends:** flujos a través de dos puertos del conmutador, con el Stem que hace la
  prueba en uno y el reflector en el otro, a tasas elegidas mediante una búsqueda
  binaria y después a la tasa de línea.
- **Measures:** el throughput, la mayor tasa de reenvío y la tasa de reenvío con la
  máxima carga ofrecida.
- **Formula:** el throughput es tramas enviadas ÷ tiempo en el mejor ensayo dentro del
  límite de pérdida. Una tasa de reenvío es tramas devueltas ÷ tiempo, y se da con la
  carga ofrecida.
- **Verdict:** se aprueba cuando se encontró un throughput, y falla cuando no se
  encontró ninguno. Queda sin veredicto cuando el equipo no podía enviar más rápido, o
  cuando pudo causar la pérdida por sí mismo.
- **Not:** una malla completa, ni lo que transporta un conmutador con todos los puertos
  ocupados. El almacenamiento de direcciones (sección 5.7), el aprendizaje de
  direcciones (5.8) y el control de congestión (5.5) se rechazan: necesitan más
  puertos.
- **Standard:** RFC 2889, sección 5.1.4, en un par de puertos.

### `rfc2889_broadcast`

- **Sends:** flujos de tramas de difusión hacia el conmutador, a tasas elegidas
  mediante una búsqueda binaria, después a la tasa de línea, y después diez tramas
  sueltas separadas 100 ms. Necesita un reflector emparejado, que responde a cada trama
  de difusión con una trama unicast.
- **Measures:** el throughput y las tasas de reenvío de las tramas de difusión, y la
  latencia de ida y vuelta de una sola, sin otra carga.
- **Formula:** como en `rfc2889_forwarding`. La latencia es el mínimo, la media y el
  máximo de las diez tramas.
- **Verdict:** se aprueba cuando se encontró un throughput, y falla cuando no se
  encontró ninguno. Queda sin veredicto cuando el equipo no podía enviar más rápido, o
  cuando pudo causar la pérdida por sí mismo. Una ejecución cuya sesión con el reflector
  termina antes de tiempo no tiene resultado.
- **Not:** lo que recibe cada uno de los demás puertos del conmutador. Una pérdida puede
  ser de la trama de difusión o de su respuesta unicast. Si otro equipo reenvía una trama
  que el conmutador perdió, la trama cuenta como entregada.
- **Standard:** RFC 2889, sección 5.10, con un puerto receptor.

## Activación de servicios

El CIR es una tasa de información: bits de trama, sin preámbulo ni separación. Una
ejecución da sus tasas objetivo, ofrecida y recibida en esas unidades, y queda sin
veredicto cuando se envió menos del 99 % del objetivo.

### `y1564_config`

- **Sends:** cuatro flujos, al 25, 50, 75 y 100 % del CIR. Un tamaño de trama, o un
  EMIX de tamaños intercalados. Con un EIR, después uno a CIR + EIR. Con la
  comprobación de policing, después uno a CIR + 125 % del EIR, o al 125 % de CIR + EIR
  cuando el EIR es menos de una quinta parte del CIR.
- **Measures:** la tasa de pérdida de tramas (FLR), el retardo medio de trama (FD) y la
  variación del retardo de trama (FDV) en cada escalón del CIR; por encima del CIR, la
  tasa de información que vuelve.
- **Formula:** FDV es el cuantil del 99,9 % del retardo − el retardo mínimo (ITU-T
  Y.1563, cláusula 8.1.5.2). A CIR + EIR, la tasa debe estar entre CIR × (1 − límite de
  FLR) y CIR + EIR. Con policing debe estar entre CIR × (1 − límite de FLR) y
  CIR + EIR + 2 %. La norma permite ahí un margen para el tamaño de ráfaga del limitador
  y deja abierto su valor; el 2 % es la elección de Stem.
- **Verdict:** se aprueba cuando cada escalón está dentro de sus límites de FLR, FD y
  FDV, y cada tasa por encima del CIR está en su intervalo.
- **Not:** una prueba con reconocimiento de color, ni una prueba de tamaños de ráfaga.
  La cláusula 8.2.2.3 de ITU-T Y.1564 califica de cuestionable la utilidad de una FDV
  de ida y vuelta, y deja para estudio posterior el EIR medido de ida y vuelta: aquí
  una trama puede sufrir policing en ambos sentidos.
- **Standard:** ITU-T Y.1564 (02/2016), cláusula 8: la prueba de escalones del CIR, y
  las pruebas, sin reconocimiento de color, del EIR (B.2) y de policing del tráfico
  (C.2).

### `y1564_perf`

- **Sends:** un flujo al CIR durante el tiempo que usted fija.
- **Measures:** lo mismo que `y1564_config`, durante toda la ejecución.
- **Formula:** como `y1564_config`.
- **Verdict:** se aprueba cuando la ejecución está dentro de sus límites de FLR, FD y
  FDV.
- **Not:** una prueba de varios servicios a la vez, ni de disponibilidad.
- **Standard:** ITU-T Y.1564 (02/2016), cláusula 8, prueba de rendimiento del servicio.

### `y1564`

- **Sends:** `y1564_config` y después `y1564_perf`, sea cual sea el resultado de la
  primera.
- **Measures:** como esas dos.
- **Formula:** como esas dos.
- **Verdict:** se aprueba cuando se aprueban ambas.
- **Not:** nada que esas dos no cubran.
- **Standard:** ITU-T Y.1564 (02/2016), cláusula 8.

### `mef_config`

- **Sends:** cuatro flujos, al 25, 50, 75 y 100 % del CIR.
- **Measures:** la tasa de pérdida de tramas (FLR), el retardo medio de trama (MFD) y el
  rango del retardo de trama (FDR) en cada escalón.
- **Formula:** FDR es el percentil 99,9 del retardo − el retardo mínimo.
- **Verdict:** se aprueba cuando cada escalón está dentro de sus límites de FLR, MFD y
  FDR.
- **Not:** una certificación, ni una prueba del EIR, de los perfiles de ancho de banda,
  de las clases de servicio, del percentil del retardo de trama ni de la variación del
  retardo entre tramas. Las métricas de MEF son en un solo sentido; estas son de ida y
  vuelta.
- **Standard:** las métricas de MEF 48.1, sección 10.1.3.

### `mef_perf`

- **Sends:** un flujo al CIR durante el tiempo que usted fija.
- **Measures:** lo mismo que `mef_config`, durante toda la ejecución.
- **Formula:** como `mef_config`.
- **Verdict:** se aprueba cuando la ejecución está dentro de sus límites de FLR, MFD y
  FDR.
- **Not:** una medida de disponibilidad.
- **Standard:** las métricas de MEF 48.1, sección 10.1.3.

### `mef`

- **Sends:** `mef_config` y, si se aprobó, después `mef_perf`.
- **Measures:** como esas dos.
- **Formula:** como esas dos.
- **Verdict:** se aprueba cuando se aprueban ambas.
- **Not:** nada que esas dos no cubran.
- **Standard:** las métricas de MEF 48.1, sección 10.1.3.

## Ruta y otras comprobaciones

### `pathcheck_throughput`

- **Sends:** tramas UDP del tamaño de un segmento TCP: una décima parte de la tasa
  objetivo durante cinco segundos, y después la tasa objetivo.
- **Measures:** la tasa que vuelve, la pérdida, el tiempo de ida y vuelta base y la tasa
  que su ventana TCP permite en esta ruta.
- **Formula:** la ventana permite flujos × ventana × 8 ÷ RTT base (RFC 6349, sección
  3.3.1).
- **Verdict:** se aprueba cuando volvió al menos el 90 % del objetivo, volvió al menos el
  95 % de las tramas, el RTT está dentro de sus límites y la ventana permite el 90 % del
  objetivo.
- **Not:** la prueba de RFC 6349, ni un throughput de TCP: no se abre ninguna conexión
  TCP.
- **Standard:** ninguna. Toma fórmulas de RFC 6349.

### `pathcheck_rtt`

- **Sends:** tramas UDP del tamaño de un segmento TCP a una décima parte de la tasa
  objetivo, durante cinco segundos.
- **Measures:** el tiempo de ida y vuelta base, y la ventana que llena la ruta a la tasa
  objetivo.
- **Formula:** la base es el RTT mínimo. La ventana es tasa objetivo × RTT base ÷ 8.
- **Verdict:** se aprueba cuando el RTT base está dentro de sus límites.
- **Not:** un descubrimiento de la MTU de la ruta, ni una búsqueda del enlace más lento.
- **Standard:** ninguna. Toma fórmulas de RFC 6349.

### `udp_probe`

- **Sends:** un número fijo de tramas UDP, una en cada intervalo.
- **Measures:** cuántas volvieron, y su tiempo de ida y vuelta.
- **Formula:** la pérdida es (enviadas − devueltas) ÷ enviadas. El rango es el RTT máximo
  − el mínimo.
- **Verdict:** ninguno. La sonda no tiene límites.
- **Not:** Ethernet OAM (ITU-T G.8013/Y.1731): no puede probar un MEP.
- **Standard:** ninguna.

### `tsn_latency`

- **Sends:** un flujo a la mitad de la tasa de línea.
- **Measures:** el retardo de ida y vuelta, su desviación media y la pérdida.
- **Formula:** la desviación media es la distancia media entre el retardo de una trama y
  el retardo medio.
- **Verdict:** se aprueba cuando el retardo máximo, la desviación media y la pérdida están
  dentro de sus límites.
- **Not:** una prueba de los horarios de compuertas, de la sincronización de tiempo ni de
  las clases de tráfico, ni de la conformidad con una norma TSN.
- **Standard:** ninguna.

### `custom_stream`

- **Sends:** un flujo con el tamaño de trama, la tasa y el tiempo que usted fija.
- **Measures:** la tasa enviada y la pérdida.
- **Formula:** la pérdida es (enviadas − devueltas) ÷ enviadas.
- **Verdict:** ninguno. No tiene límites.
- **Not:** una medición del retardo.
- **Standard:** ninguna.
