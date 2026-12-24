# Tactrix OpenPort 2.0

`me7logger` talks to an OpenPort 2.0 as a J2534-class K-line cable. It
speaks the cable protocol. It does not load a 32-bit J2534 DLL.

USB id `0403:cc4d` is the cable. `0403:cc4c` is the same unit with a
microSD card; remove the card. `0403` alone is not enough: a real FTDI
UART stays FTDI.

| OS | Node |
| --- | --- |
| macOS | `/dev/cu.usbmodem*` |
| Linux | `/dev/ttyACM*` |
| Windows | COM when `usbser.sys` bound the cable; otherwise the Tactrix or WinUSB device path |

`me7logger usb` lists OpenPort with FTDI and CH340. On Windows that
includes a cable bound to the Tactrix `openport.sys` driver, which does
not create a COM port. The firmware owns 5-baud and the 25/25 ms
fast-init pulse. The cable does not echo TX, so `--no-echo` is automatic.

Slow init and fast init both work. Bootmode is out of scope for this
logger.
