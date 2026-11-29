"""Launch an installed desktop MSIX through its registered application ID."""
import ctypes
from ctypes import wintypes
import os
import subprocess
import sys
import threading
import uuid


def guid(value):
    return (ctypes.c_byte * 16).from_buffer_copy(uuid.UUID(value).bytes_le)


class InstalledApp:
    def __init__(self, app_id, arguments):
        ole = ctypes.OleDLL("ole32")
        ole.CoInitializeEx(None, 2)
        manager = ctypes.c_void_p()
        cls = guid("45BA127D-10A8-46EA-8AB7-56EA9078943C")
        interface = guid("2E941141-7F97-4756-BA1D-9DECDE894A3D")
        try:
            ole.CoCreateInstance(ctypes.byref(cls), None, 0x17, ctypes.byref(interface), ctypes.byref(manager))
            table = ctypes.cast(manager, ctypes.POINTER(ctypes.POINTER(ctypes.c_void_p))).contents
            activate = ctypes.WINFUNCTYPE(ctypes.HRESULT, ctypes.c_void_p, wintypes.LPCWSTR, wintypes.LPCWSTR,
                                           wintypes.DWORD, ctypes.POINTER(wintypes.DWORD))(table[3])
            pid = wintypes.DWORD()
            activate(manager, app_id, subprocess.list2cmdline(arguments), 0, ctypes.byref(pid))
            self.pid = pid.value
        finally:
            if manager.value:
                ctypes.WINFUNCTYPE(wintypes.ULONG, ctypes.c_void_p)(table[2])(manager)
            ole.CoUninitialize()
        self.kernel = ctypes.WinDLL("kernel32", use_last_error=True)
        self.kernel.OpenProcess.restype = wintypes.HANDLE
        handle = self.kernel.OpenProcess(0x100000 | 0x1000 | 1, False, self.pid)
        if not handle:
            raise ctypes.WinError(ctypes.get_last_error())
        self.handle = wintypes.HANDLE(handle)
        self.returncode = None

    def poll(self):
        if self.returncode is None and self.kernel.WaitForSingleObject(self.handle, 0) == 0:
            code = wintypes.DWORD()
            self.kernel.GetExitCodeProcess(self.handle, ctypes.byref(code))
            self.returncode = code.value
            self.kernel.CloseHandle(self.handle)
        return self.returncode

    def kill(self):
        if self.poll() is None:
            self.kernel.TerminateProcess(self.handle, 1)

    def wait(self, timeout=None):
        if self.returncode is None:
            result = self.kernel.WaitForSingleObject(self.handle, 0xFFFFFFFF if timeout is None else int(timeout*1000))
            if result != 0:
                raise TimeoutError("Installed desktop app did not exit")
        return self.poll()


if __name__ == "__main__":
    app = InstalledApp(sys.argv[1], sys.argv[2:])
    print(app.pid, flush=True)
    def close_on_eof():
        while os.read(0, 1024):
            pass
        app.kill()
    threading.Thread(target=close_on_eof, daemon=True).start()
    sys.exit(app.wait())
