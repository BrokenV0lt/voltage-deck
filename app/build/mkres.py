import struct, io, sys

#BOLT=[112,4,158,4,128,58,146,58,104,112,124,112,86,160,100,160,50,198,62,146,72,154,92,118,72,118,102,64,84,64]
#CRACK=[-4,132,22,124,34,130,50,116,66,114,80,100,94,103,104,86,113,82,122,66,138,63,154,48,172,50,186,36,204,30]

# The icon itself is drawn by the app's own code (icon.go): `go run . --write-icon app.ico`, then pass it here.
ico=open(sys.argv[2],"rb").read()
# parse ICO
_,typ,count=struct.unpack_from("<HHH",ico,0)
icons=[];grp=struct.pack("<HHH",0,1,count)
for i in range(count):
    w,h,cc,res,planes,bpp,size,off=struct.unpack_from("<BBBBHHII",ico,6+16*i)
    icons.append(ico[off:off+size])
    grp+=struct.pack("<BBBBHHIH",w,h,cc,res,planes,bpp,size,i+1)

manifest=b'''<?xml version="1.0" encoding="UTF-8" standalone="yes"?>
<assembly xmlns="urn:schemas-microsoft-com:asm.v1" manifestVersion="1.0">
  <assemblyIdentity type="win32" name="Voltage.Deck" version="2.1.0.0" processorArchitecture="amd64"/>
  <description>Voltage Deck</description>
  <dependency><dependentAssembly>
    <assemblyIdentity type="win32" name="Microsoft.Windows.Common-Controls" version="6.0.0.0" processorArchitecture="*" publicKeyToken="6595b64144ccf1df" language="*"/>
  </dependentAssembly></dependency>
  <trustInfo xmlns="urn:schemas-microsoft-com:asm.v3"><security><requestedPrivileges>
    <requestedExecutionLevel level="asInvoker" uiAccess="false"/>
  </requestedPrivileges></security></trustInfo>
  <compatibility xmlns="urn:schemas-microsoft-com:compatibility.v1"><application>
    <supportedOS Id="{8e0f7a12-bfb3-4fe8-b9a5-48fd50a15a9a}"/>
  </application></compatibility>
  <application xmlns="urn:schemas-microsoft-com:asm.v3"><windowsSettings>
    <dpiAware xmlns="http://schemas.microsoft.com/SMI/2005/WindowsSettings">true</dpiAware>
  </windowsSettings></application>
</assembly>
'''

# resources: type -> [(id, data)]
res={3:[(i+1,d) for i,d in enumerate(icons)],14:[(1,grp)],24:[(1,manifest)]}
LANG=0x0409
types=sorted(res)
# layout: root dir, type dirs, name dirs, then data entries, then data
def dirsize(n): return 16+8*n
off=dirsize(len(types))
type_off={}
for t in types:
    type_off[t]=off; off+=dirsize(len(res[t]))
name_off={}
for t in types:
    for (i,_) in res[t]:
        name_off[(t,i)]=off; off+=dirsize(1)
entry_off={}
for t in types:
    for (i,_) in res[t]:
        entry_off[(t,i)]=off; off+=16
data_off={}
for t in types:
    for (i,d) in res[t]:
        off=(off+7)&~7; data_off[(t,i)]=off; off+=len(d)
total=(off+7)&~7
sec=bytearray(total)
def wdir(at,entries):
    struct.pack_into("<IIHHHH",sec,at,0,0,0,0,0,len(entries))
    for k,(eid,target,isdir) in enumerate(entries):
        struct.pack_into("<II",sec,at+16+8*k,eid,target|(0x80000000 if isdir else 0))
wdir(0,[(t,type_off[t],True) for t in types])
relocs=[]
for t in types:
    wdir(type_off[t],[(i,name_off[(t,i)],True) for (i,_) in res[t]])
    for (i,d) in res[t]:
        wdir(name_off[(t,i)],[(LANG,entry_off[(t,i)],False)])
        e=entry_off[(t,i)]
        struct.pack_into("<IIII",sec,e,data_off[(t,i)],len(d),0,0)
        relocs.append(e)
        sec[data_off[(t,i)]:data_off[(t,i)]+len(d)]=d

hdr=20; sh=40
raw_ptr=hdr+sh
rel_ptr=raw_ptr+len(sec)
sym_ptr=rel_ptr+10*len(relocs)
out=bytearray()
out+=struct.pack("<HHIIIHH",0x8664,1,0,sym_ptr,1,0,0)
out+=struct.pack("<8sIIIIIIHHI",b".rsrc\0\0\0",0,0,len(sec),raw_ptr,rel_ptr,0,len(relocs),0,0x40000040)
out+=sec
for r in relocs: out+=struct.pack("<IIH",r,0,3)  # IMAGE_REL_AMD64_ADDR32NB
out+=struct.pack("<8sIhHBB",b".rsrc\0\0\0",0,1,0,3,0)
out+=struct.pack("<I",4)
open(sys.argv[1],"wb").write(out)
print("syso",len(out),"bytes,",len(icons),"icons")
