# PyInstaller 6.22.3 spec for MunimJi PC Agent (Windows --onefile)
a = Analysis(
    ['src/munimji/main.py'],
    pathex=['src'],
    datas=[
        ('../config/udf_registry.json', 'config'),
        ('../config/business_types_config.json', 'config'),
        ('../tdl_helpers', 'tdl_helpers'),
        ('static', 'static'),
    ],
    hiddenimports=['pdfplumber', 'pypdf', 'reportlab', 'pytesseract', 'lxml', 'openpyxl'],
    noarchive=False,
)
pyz = PYZ(a.pure)
exe = EXE(
    pyz, a.scripts, a.binaries, a.datas,
    name='MunimJiAgent-2.1.0',
    console=True,
    upx=True,
)
