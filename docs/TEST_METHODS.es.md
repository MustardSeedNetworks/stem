# Métodos de prueba

<!-- Translation of TEST_METHODS.md, sentence by sentence, for reports in Spanish.
     A native speaker has not checked it yet.
     It keeps the English names of the parts, which the report code reads.
     English SHA-256: 22feb5c3ac68fd9f127af6ed59f24c1ae38f39b6aebe73c950d1ee01d0954910 -->

Qué envía cada prueba de Stem, qué mide y qué significa su resultado. El texto en
inglés, `TEST_METHODS.md`, es el original.

## Lo que todas las pruebas tienen en común

- **Setup.** Un Stem que hace la prueba y un Stem reflector, con un puerto cada
  uno. El reflector devuelve cada trama a quien la envió. En `two_way_throughput` envía
  en cambio tramas propias.
- **Traffic.** UDP sobre IPv4, salvo `rfc6349_throughput`, que usa TCP. Ninguna prueba
  envía Ethernet OAM.
- **Round trips.** Cada retardo es de ida y vuelta, y cada pérdida puede ocurrir en
  la ida o en la vuelta. `rfc6349_throughput` mide cada sentido por separado, pero sus
  retardos también son de ida y vuelta. `two_way_throughput` cuenta la pérdida de cada
  sentido por separado y no da ningún retardo.
- **Pairing.** `rfc2889_broadcast`, `rfc6349_throughput` y `two_way_throughput` necesitan que el dispositivo
  de la dirección del par esté guardado y emparejado con su reflector. Las demás no,
  pero si ese dispositivo está emparejado, su reflector también debe identificarse con
  su certificado antes de cada una. Esa identificación sale por la interfaz de prueba,
  igual que la prueba. Demuestra quién respondió justo antes de la prueba, no durante ella.
- **Frame size.** Incluye la secuencia de comprobación de trama. El preámbulo y la
  separación, 20 bytes por trama en la línea, se suman aparte.
- **VLAN.** Todas las pruebas salvo `rfc6349_throughput` pueden enviar sus tramas con
  una etiqueta 802.1Q: un ID de VLAN y una prioridad. Los tamaños de trama y las tasas
  cuentan los 4 bytes de la etiqueta, así que la trama más pequeña es de 68 bytes y la
  mayor estándar de 1522. La etiqueta de cada trama que vuelve se compara con la que
  llevaba al enviarse. Una trama cuya etiqueta cambió o falta, o que volvió con una
  segunda etiqueta, cuenta como recibida, no como perdida. Un Reflector emparejado
  indica si devuelve las etiquetas sin cambios, algo que no puede hacer en una interfaz
  VLAN. Si es así, una trama de ese tipo hace fallar la prueba; si no se sabe, como con
  todo dispositivo sin emparejar, la prueba queda sin veredicto. El resultado no dice en
  qué sentido cambió una etiqueta. Probado en enlaces virtuales, todavía no en una
  tarjeta de red física. Una prueba sin etiqueta también cuenta las tramas que vuelven
  con una, y no lo dice.
- **DSCP.** Todas las pruebas salvo `rfc6349_throughput` pueden enviar sus tramas con un
  valor DSCP, de 0 a 63, en la cabecera IPv4. Stem prueba solo sobre IPv4. El valor de
  cada trama que vuelve se compara con el que llevaba al enviarse, sin los dos bits
  inferiores, que son para la congestión. Una trama cuyo valor cambió cuenta como
  recibida. El resultado nombra todos los valores que volvieron, primero el más
  frecuente. Un valor cambiado hace fallar la prueba cuando un Reflector emparejado
  indica que devuelve el valor sin cambios. Si no, eso no se sabe y la prueba queda sin
  veredicto. El resultado no dice en qué sentido cambió el valor.
- **Counting.** Cada trama lleva un número y se cuenta una sola vez, por muchas
  veces que vuelva.
- **Rates.** Una tasa se calcula sobre el tiempo dedicado a enviar.
- **Link speed.** Los porcentajes se refieren a la velocidad que indica el controlador
  de la interfaz, o a una menor que usted introduce para una ruta más lenta que el
  enlace. Cuando el controlador no indica ninguna, como en muchas máquinas virtuales, no
  se ejecuta ninguna prueba hasta que usted la introduzca. Un valor introducido
  pertenece a una sola tarjeta y deja de valer cuando su controlador indica otra
  velocidad. El resultado dice quién dio la velocidad, muestra lo que indica el puerto
  junto a un valor introducido menor, y señala si es una tarjeta virtual, que fija ella
  misma su velocidad. Tres enlaces transportan menos de lo que indican. Uno semidúplex
  se cuenta a la mitad de su velocidad, porque las tramas también vuelven por él. Una
  agregación de enlaces se cuenta a la velocidad de su miembro activo más lento, porque
  una prueba usa un solo miembro. En una interfaz VLAN, cada trama se cuenta con los 4
  bytes de su etiqueta. Una prueba que enviaría más de lo que transporta el enlace, con
  cualquiera de sus tamaños de trama y contando el preámbulo y la separación, no
  empieza. Una tasa predeterminada que no cabe se reduce. La velocidad se vuelve a leer
  antes de cada prueba y de cada tamaño de trama: si bajó, la ejecución se detiene, y
  una prueba durante la que bajó queda sin veredicto. El enlace del extremo remoto se
  comprueba antes de cada prueba solo si el dispositivo está emparejado. Si no, un
  enlace más lento allí parece una pérdida en la ruta.
- **A lost link.** Una prueba no se considera medida si el puerto que usa se quedó sin
  enlace en cualquier momento mientras se ejecutaba, o si fue desactivado: en ese caso
  se pierden tramas y nada indica si la causa fue el cable, el puerto o el dispositivo.
  No empieza ningún ensayo más. Reiniciar el reflector en el otro equipo durante una
  prueba también puede cortar el enlace, y entonces la prueba tampoco se considera
  medida. Solo se permite que pierda el enlace el flujo de `rfc2544_reset`, porque un
  dispositivo conectado al mismo cable lo interrumpe al reiniciarse. En una agregación
  de enlaces o un puente, Stem vigila también las tarjetas de red que hay por debajo,
  pero no los puertos virtuales.
- **Timing.** El retardo de cada trama que vuelve se mide con el reloj del Stem que
  hace la prueba. El mínimo, la media y el máximo son exactos. Un percentil nunca
  es demasiado bajo, y es demasiado alto en un 0,78 % como máximo.
- **Verdicts.** Aprobado, fallido, sin veredicto o error. Si el equipo que ejecuta
  Stem no puede enviar lo bastante rápido, el resultado lo dice y nunca es un
  aprobado.
- **A silent reflector.** Cuando no vuelve ninguna trama, el resultado es un error, no un
  servicio fallido: no se midió nada. Un servicio que responde y después deja de
  responder sí ha fallado.
- **A busy computer.** Y.1564, MEF, TSN y la comprobación de throughput de la ruta
  no dan por fallido un servicio por algo que pudo causar el propio equipo que
  ejecuta Stem. Tienen en cuenta que lleguen las tramas que envió antes de tiempo,
  las respuestas que descartó su propio socket y el tiempo que las tramas estuvieron en
  su tarjeta de red y las respuestas esperaron a ser leídas. Un incumplimiento dentro de
  ese margen queda sin veredicto. Uno mayor es un fallo.
- **A pause.** Las tramas que tocaba enviar mientras el equipo que ejecuta Stem estaba
  parado, y que no caben después en la línea, no se envían. No cuentan como enviadas ni
  como perdidas. Si son más del 0,02 %, lo máximo que pueden diferir dos relojes
  Ethernet, el resultado lo dice. Un ensayo de throughput con una pausa así se repite
  una vez.
- **Long tests at line rate.** Un dispositivo o un extremo remoto cuyo reloj es más lento
  que el de este equipo acumula su propia cola al 100 %, y Stem no puede verla: use el
  99,98 % o menos.

## RFC 2544

### `rfc2544_throughput`

- **Sends:** un flujo por ensayo, a tasas elegidas mediante una búsqueda binaria
  desde la tasa de línea hacia abajo. Un tamaño de trama, o un IMIX: un flujo de
  tamaños intercalados.
- **Measures:** la tasa más alta a la que la pérdida se mantiene dentro del límite.
- **Formula:** tramas enviadas ÷ tiempo de envío, en el mejor ensayo. La pérdida es
  (enviadas − devueltas) ÷ enviadas.
- **Verdict:** se aprueba cuando se encontró una tasa, y falla cuando no se encontró
  ninguna. Queda sin veredicto cuando el equipo no podía enviar más rápido, cuando se
  detuvo en el mejor ensayo y también en su repetición, o cuando pudo causar por sí
  mismo la pérdida a la tasa siguiente, incluidas las repeticiones: la tasa es entonces
  una cota inferior.
- **Not:** una comparación con la tasa que el dispositivo debería alcanzar.
- **Standard:** RFC 2544, sección 26.1, que no admite ninguna pérdida.

### `rfc2544_latency`

- **Sends:** un flujo a la tasa de throughput, que mide primero.
- **Measures:** el retardo de ida y vuelta: mínimo, media, máximo, desviación media
  y percentiles, y cuánto de la media y del máximo pudo añadir el propio equipo que
  ejecuta Stem.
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
- **Formula:** la media, entre los ensayos, de una búsqueda que termina dentro del 1 %.
  Una pausa de este equipo ayuda al dispositivo, porque sus búferes se vacían mientras
  tanto. Solo cuentan las ráfagas que volvieron completas. La cifra es la parte más
  larga de una de ellas, menos pausa × f ÷ (1 − f) por cada pausa que contiene esa
  parte. f procede de otras ráfagas, las más largas que perdieron tramas: es la
  proporción que volvió, contando como devuelta una de las tramas perdidas y con un
  máximo del 99,99 %. La primera de ellas se envía una vez más y solo cuenta para f si
  vuelven a perderse tramas; entre las de una misma longitud se toma la proporción más
  alta. Así, una perturbación en una sola ráfaga no determina f. Las ráfagas en las que
  este equipo descartó tramas no cuentan para f. Si ninguna ráfaga cuenta para f, f es
  el 99,9 %. Cada ensayo usa el valor de f conocido en ese momento. Los relojes de este
  equipo y de la tarjeta de red pueden diferir hasta en un 0,02 %. Si ninguna ráfaga
  cuenta para f, ese 0,02 % del tiempo no se cuenta como pausa. Si alguna cuenta, se
  resta de la cifra 0,02 % × f ÷ (1 − f), con un máximo del 20 %.
- **Verdict:** ninguno. RFC 2544 no fija ningún límite. Si las pausas restan más del 2 %
  a una ráfaga, esta se envía de nuevo, hasta tres veces. Si aun así restan más, el
  resultado es un límite inferior. Si en un ensayo posterior las pausas o la diferencia
  entre los relojes no dejan casi nada de la ráfaga, la prueba termina ahí y el informe
  dice cuántos ensayos cuentan. Con un dispositivo que reenvía a más del 99 % de la tasa
  de línea, aproximadamente, el resultado es solo un límite inferior, porque la
  diferencia entre los dos relojes oculta el límite real. Con una tarjeta de red que no
  informa de lo que ha enviado, esto ocurre ya a partir del 98 %, aproximadamente. En
  estos casos, la ráfaga no se envía de nuevo. Queda sin veredicto y sin cifra cuando
  las pausas o la diferencia entre los relojes no dejan casi nada de la ráfaga. Si una
  ráfaga perdió una trama antes de llegar a la mitad de la longitud de otra que volvió
  completa, el resultado dice que la cifra no es el tamaño de los búferes.
- **Not:** el tamaño de los búferes del dispositivo, que también depende de la rapidez
  con que reenvía. Si este equipo hizo pausas, la cifra puede resultar demasiado alta
  con un dispositivo cuya tasa de reenvío cambia durante una ráfaga o está entre el
  99,9 % y el 100 % de la tasa de línea, o si se perdieron tramas fuera de los búferes
  del dispositivo. Si las dos primeras ráfagas que cuentan para f perdieron tramas de
  esa forma, el resultado del primer ensayo puede ser demasiado alto: un 12 % en una
  simulación con una pausa de 0,5 ms cada 50 ms. No se detecta una pausa de la propia
  tarjeta de red. Una ráfaga puede salir hasta un 0,04 % más lenta que la línea, medida
  con el reloj de la línea: un 0,02 % por los relojes y otro 0,02 % porque Stem envía
  con ese margen por debajo de la tasa de línea si la tarjeta de red no informa de lo
  que ha enviado. Por eso, cuando una ráfaga de 2 s volvió completa, el límite del
  dispositivo puede ser menor que esa ráfaga, hasta en un 0,04 % ÷ (1 − f). Una ráfaga
  que volvió completa no permite medir f. Esa diferencia es de hasta el 4 % si el
  dispositivo reenvía al 99 % de la tasa de línea, y de hasta el 40 % si reenvía al
  99,9 %.
- **Standard:** RFC 2544, sección 26.4, que recomienda 50 ensayos; el valor
  predeterminado es 3.

### `rfc2544_system_recovery`

- **Sends:** un flujo ininterrumpido: el 110 % del throughput medido, o la tasa de
  línea si es menor, durante 60 segundos, y después la mitad de esa tasa.
- **Measures:** cuánto tiempo sigue el dispositivo perdiendo tramas después de que
  baja la tasa.
- **Formula:** hora de envío de la última trama perdida − el instante en que bajó la
  tasa, promediado entre los ensayos. Su precisión es de una separación entre tramas
  más el tiempo que las tramas estuvieron en la tarjeta de red, que el resultado indica,
  por lo que una recuperación más corta aparece como aproximadamente 0.
- **Verdict:** ninguno. RFC 2544 no fija ningún límite. Si el equipo que ejecuta Stem hizo
  una pausa mientras el dispositivo se recuperaba, el ensayo se repite una vez. Si vuelve
  a ocurrir, el resultado lo dice y no da ningún tiempo.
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
veredicto cuando se envió menos del 99 % del objetivo. Un paso de configuración enviado
por debajo de eso, con todos los límites cumplidos, se repite una vez. La ejecución
conserva la tasa y la pérdida de ambos intentos y se juzga por el segundo. Un paso que
no cumplió un límite nunca se repite.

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

### `two_way_throughput`

- **Sends:** tramas UDP en los dos sentidos a la vez, cada uno con su propia tasa: este
  equipo hacia un reflector emparejado, y el reflector un flujo propio de vuelta. Ninguno
  devuelve las tramas del otro.
- **Measures:** en cada sentido, las tramas enviadas y recibidas, las que estaban previstas
  y no se enviaron, y las que descartó el propio equipo receptor. También, cuánto creció el
  retardo durante el ensayo.
- **Search:** el primer ensayo usa las dos tasas indicadas. Si un sentido no se mantiene
  dentro de sus límites, se reduce su tasa mientras el otro mantiene su carga, primero el
  sentido hacia el reflector. Las tasas halladas solo cuentan si los dos sentidos las
  mantuvieron juntos en un mismo ensayo, y quedan a menos de un 0,1 % de la tasa indicada
  por debajo de lo que admite la ruta, o a menos de 10 tramas por ensayo con tasas bajas.
  Cuando un sentido admite al menos un 1 % más al reducir el otro, los dos comparten algo
  en la ruta o en un equipo. El resultado dice entonces que sus tasas son uno de varios
  pares. Las tasas halladas se basan siempre en un ensayo de 60 s o más: después de
  ensayos más cortos, se prueban una vez más durante 60 s. Si no se mantienen en
  él, la búsqueda sigue a partir de lo que mostró ese ensayo. Cuando no se permite pérdida
  y solo creció el retardo, la ruta no admite más de lo que entregó entonces: se prueba
  durante 60 s una tasa justo por debajo, y después una claramente superior. Si esta
  también se mantiene, la búsqueda sigue hacia arriba.
- **Formula:** pérdida = (tramas enviadas - tramas recibidas) ÷ tramas enviadas, cada
  sentido por separado. Los dos extremos envían durante 2 s antes y después de la parte
  medida, así que toda ella tiene la carga del otro sentido. Cuando han dejado de enviar,
  escuchan durante 2 s más, el tiempo que la sección 23 de RFC 2544 concede a las últimas
  tramas. Una trama medida que llega después cuenta como perdida. El crecimiento del
  retardo es la pendiente de la recta que pasa por los retardos medios de las tramas
  enviadas en cada vigésima parte del tiempo medido, multiplicada por ese tiempo. Para eso
  no hace falta que coincidan los relojes de los dos extremos.
- **Verdict:** se supera cuando los dos sentidos se mantienen dentro de la pérdida que
  usted permite con las tasas que indicó, juntos en un mismo ensayo. Falla cuando un
  sentido pierde claramente más con ellas, o cuando su retardo crece más que la suma de 20
  ms, el 0,1 % del tiempo medido y tres veces el error estándar de ese crecimiento: la
  ruta entrega entonces más despacio de lo que se envían las tramas, y una cola retiene el
  resto. Cuando solo creció el retardo, el ensayo se repite durante 60 s o más, y una tasa
  solo falla por ese motivo si el mismo sentido termina así en dos ensayos largos seguidos.
  Si termina así un sentido en un ensayo y el otro en el siguiente hasta agotar las
  repeticiones, la prueba queda sin veredicto. Los ensayos siguientes duran lo mismo. En
  simulación, hasta un 0,9 % de las pruebas falló aun así en una ruta que admite las tasas
  pero cuyo retardo fluctúa 60 ms. La pérdida que pudo causar uno de los dos equipos no se
  atribuye a la ruta: la prueba queda entonces sin veredicto, igual que cuando un equipo no
  puede saber qué descartó o envió menos del 99 % de una tasa sin una pérdida clara, o
  cuando llegaron tramas de menos de 5 de las 20 partes. Un ensayo así se repite hasta tres
  veces.
- **Time:** la búsqueda tiene tantos ensayos como caben en la hora que puede durar una
  sesión con el reflector, 60 como máximo. Si no bastan, el resultado lo dice e indica,
  como no confirmadas, las tasas más altas que se mantuvieron a la vez y durante cuánto
  tiempo lo hicieron.
- **Not:** el retardo en sí, ni una tasa superior a la que usted indica. No dice en qué
  punto de la ruta se pierden las tramas. Una tasa que supera solo un poco la que admite
  la ruta llena una cola demasiado despacio para que se note. El resultado dice cuánto
  tenía que superarla para que esta prueba lo notara. Si la ruta deja pasar primero una
  ráfaga, puede ser más. Un retardo que salta 50 ms una vez, como cuando cambia el camino
  de las tramas, puede parecer una cola en un ensayo de pocos segundos, pero no en uno de
  60 s. La
  tasa más baja es de 0,2 Mbps.
- **Standard:** método propio de Stem. La sección 14 de RFC 2544 describe pruebas en los dos
  sentidos con tasas iguales, y ninguna búsqueda con una tasa para cada uno.

### `rfc6349_throughput`

- **Sends:** datos por conexiones TCP a un reflector emparejado, con el TCP del propio
  sistema operativo en ambos extremos: primero hacia el reflector y después desde él.
  Todas las conexiones de un sentido se abren primero y después empiezan a la vez.
- **Measures:** el tiempo de ida y vuelta base y, para cada sentido, el goodput, los
  bytes reenviados, el tiempo de ida y vuelta bajo carga, y cuánto tiempo frenaron a TCP
  la ventana o el búfer de envío.
- **Formula:** la base es el tiempo de ida y vuelta más bajo de una conexión inactiva. El
  goodput es lo que recibieron todas las conexiones ÷ el tiempo desde el primer inicio
  hasta el último final. Tasa alcanzable = enlace más lento × segmento ÷ (MTU de la
  ruta + 38). Relación de tiempo de transferencia = tasa alcanzable ÷ goodput.
  Eficiencia = (bytes enviados − bytes reenviados) ÷ bytes enviados. Retardo de búfer =
  (tiempo medio de ida y vuelta bajo carga, muestreado cada segundo − base) ÷ base. El
  producto ancho de banda-retardo es enlace más lento × base ÷ 8.
- **Above the achievable rate:** un enlace no puede transportar más que eso, pero un
  limitador de tráfico puede dejar pasar más, porque la mayoría cuenta solo una parte de
  cada trama. Uno ajustado a 50 Mbps que no cuenta la secuencia de comprobación, el
  preámbulo ni la separación deja pasar 47,8 Mbps de datos en paquetes de 1500 bytes,
  mientras que un enlace de 50 Mbps transporta 47,1. El resultado lo dice entonces. Para
  juzgar con exactitud un servicio así, introduzca la tasa que su límite produce en la
  línea: aquí, 50 × 1538 ÷ 1514 = 50,8 Mbps.
- **Verdict:** se aprueba cuando ambos sentidos cumplen todos los límites que usted fija, y
  falla cuando uno incumple un límite. Queda sin veredicto si no hay ningún límite, cuando
  el equipo que envía no mantuvo datos en camino, o cuando no se midió un valor para el que
  usted fijó un límite, como el tiempo de ida y vuelta bajo carga en una ejecución de un
  segundo más o menos. También cuando un equipo explica una transferencia lenta: su ventana
  de recepción o su búfer de envío frenó a TCP y es demasiado pequeño para la tasa con el
  tiempo de ida y vuelta base. El resultado indica entonces el equipo y la ventana que hay
  que fijar. Una ventana lo bastante grande no es excusa, por mucho que la haya llenado la
  cola de una ruta lenta.
- **Long paths:** TCP necesita tiempo para alcanzar su tasa, así que un enlace en buen
  estado puede incumplir una relación de tiempo de transferencia de 1,2 con una sola
  conexión. En una ruta emulada de 100 Mbps y 100 ms, una conexión alcanzó 75 Mbps en 8 s,
  e iperf3 alcanzó 72. Fije ahí un límite menos estricto, una transferencia más larga o más
  conexiones.
- **Not:** ambos sentidos a la vez, ni una búsqueda de la MTU de la ruta o del enlace más
  lento: la MTU es la que usa el sistema operativo, y la tasa del enlace la da usted.
  RFC 6349 resta 40 bytes de cabeceras; Stem resta los que la conexión usó de verdad, 12 más
  con marcas de tiempo de TCP. Tampoco detecta un retardo que alguien añada solo mientras la
  conexión está inactiva. Eso eleva la base, y el retardo de búfer parece entonces mejor de
  lo que es.
- **Standard:** RFC 6349, secciones 3 y 4.

Qué cubre de RFC 6349:

| Sección | Qué pide la RFC | Stem |
| --- | --- | --- |
| 3.1 | Hallar la MTU de la ruta sin depender de ICMP (RFC 4821) | **No se hace.** El resultado da la MTU que usa el sistema operativo. |
| 3.2.1 | Tiempo de ida y vuelta base, como el valor más bajo observado | Se hace, en una conexión inactiva justo antes de las transferencias. La RFC también aconseja las horas de poco tráfico: eso depende de usted. |
| 3.2.2 | Medir el ancho de banda del cuello de botella en cada sentido, sin TCP | **No se hace.** Usted da la tasa, una sola para ambos sentidos. |
| 3.3 | Cada sentido por separado | Se hace, primero hacia el reflector. |
| 3.3 | Después, ambos sentidos a la vez (recomendado) | **No se hace.** |
| 3.3.1 | Ventana y búfer de envío al menos iguales al producto ancho de banda-retardo, y los mismos en ambos extremos | Los fija usted o los elige el sistema operativo. El resultado da el producto ancho de banda-retardo y cuánto tiempo frenó la ventana a TCP. |
| 4.1 | Relación de tiempo de transferencia | Se hace, con una transferencia de duración fija y no de tamaño fijo. |
| 4.2, 5.1 | Eficiencia de TCP, también para cada conexión | Se hace, en Linux. |
| 4.3 | Retardo de búfer, con una muestra del tiempo de ida y vuelta por segundo | Se hace, en Linux. |
| 5 | Más de 30 segundos | El valor predeterminado es de 31 segundos en cada sentido. |
| 5.1 | Una conexión o varias | Se hace, de 1 a 64. |
| 5.2 | Una serie de tamaños de ventana en un solo informe | **No se hace.** Ejecute la prueba una vez para cada ventana. |
| - | Aprobado o fallido | La RFC no fija ningún límite. Se usan los suyos. |

Comparación con iperf3: si la ventana se deja al sistema operativo, ambos dan la misma
tasa en una ruta limpia. En una ruta que perdía el 1 % de sus tramas, Stem dio valores
alrededor de un 4 % más bajos que iperf3 3.18, en 40 transferencias de cada uno. **Con una
ventana fijada, iperf3 muestra una tasa más alta.** Stem mantiene TCP en la ventana que usted
fija, también cuando Linux eleva el límite por sí mismo durante la transferencia.
`iperf3 -w` solo fija los búferes del socket, y Linux permite entonces más datos en camino
que eso. Con 16 KB en una ruta con un tiempo de ida y vuelta de 20 ms, la ventana permite
6,55 Mbps como máximo: Stem midió de 5,7 a 6,3, e iperf3 de 6,6 a 6,8, para lo que hacen
falta unos 18 KB. La pérdida es aleatoria, así que en una ruta que pierde tramas compare la
media de varias ejecuciones de cada uno, y altérnelos.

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
