// Read the actual Windows package family, including Windows' publisher encoding.
// No package registration or AppContainer profile creation is needed.
#include <windows.h>
#include <appxpackaging.h>
#include <sddl.h>
#include <shlwapi.h>
#include <userenv.h>
#include <wrl/client.h>
#include <cstdio>
#include <cwchar>

using Microsoft::WRL::ComPtr;

static HRESULT readIdentity(const wchar_t* path) {
    ComPtr<IStream> stream;
    ComPtr<IAppxFactory> factory;
    ComPtr<IAppxManifestReader> reader;
    ComPtr<IAppxManifestPackageId> id;
    HRESULT hr = SHCreateStreamOnFileEx(path, STGM_READ | STGM_SHARE_DENY_WRITE,
                                         FILE_ATTRIBUTE_NORMAL, FALSE, nullptr, &stream);
    if (FAILED(hr)) return hr;
    hr = CoCreateInstance(__uuidof(AppxFactory), nullptr, CLSCTX_INPROC_SERVER,
                          IID_PPV_ARGS(&factory));
    if (FAILED(hr)) return hr;
    hr = factory->CreateManifestReader(stream.Get(), &reader);
    if (FAILED(hr)) return hr;
    hr = reader->GetPackageId(&id);
    if (FAILED(hr)) return hr;
    LPWSTR family = nullptr;
    hr = id->GetPackageFamilyName(&family);
    if (FAILED(hr)) return hr;
    PSID sid = nullptr;
    hr = DeriveAppContainerSidFromAppContainerName(family, &sid);
    if (SUCCEEDED(hr)) {
        LPWSTR text = nullptr;
        if (ConvertSidToStringSidW(sid, &text)) {
            std::wprintf(L"%ls\n%ls\n", family, text);
            LocalFree(text);
        } else {
            hr = HRESULT_FROM_WIN32(GetLastError());
        }
        FreeSid(sid);
    }
    CoTaskMemFree(family);
    return hr;
}

int wmain(int argc, wchar_t** argv) {
    if (argc != 2) return 2;
    HRESULT hr = CoInitializeEx(nullptr, COINIT_MULTITHREADED);
    if (FAILED(hr)) return 1;
    hr = readIdentity(argv[1]);
    CoUninitialize();
    if (FAILED(hr)) std::fprintf(stderr, "Windows package identity: 0x%08lx\n", hr);
    return FAILED(hr) ? 1 : 0;
}
