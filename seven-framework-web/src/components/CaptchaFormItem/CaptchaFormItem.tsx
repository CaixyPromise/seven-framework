import {forwardRef, useCallback, useEffect, useImperativeHandle, useRef, useState} from "react";
import ImageCaptcha from '@/components/ImageCaptcha';
import {getCaptchaUsingGet1} from "@/api/captchaController";
import {message} from "antd";
import useAsyncHandler from "@/hooks/useAsyncHandler";
import {CaptchaFormTypeProps} from "@/components/CaptchaFormItem/typing";


const CaptchaFormItem: CaptchaFormTypeProps.ComponentReturnType = forwardRef<
    CaptchaFormTypeProps.CaptchaFormItemHandle,
    CaptchaFormTypeProps.CaptchaFormItemProps
>(({ setCaptchaId, captchaItemId }, ref) =>
    {
        const [ captcha, setCaptcha ] = useState<string>('');
        const [ queryCaptchaHandler, loading ] = useAsyncHandler<API.CaptchaVO>();

        const fetchCaptcha = useCallback(async () =>
        {
            const captchaResponse = await queryCaptchaHandler(async () =>
            {
                const { data, code } = await getCaptchaUsingGet1();
                if (code !== 0)
                {
                    return Promise.reject()
                }
                return data as API.CaptchaVO
            }, [], () => message.error('获取验证码失败, 请点击重新刷新'));
            if (captchaResponse)
            {
                setCaptcha(captchaResponse.codeImage || ""); // 存储Base64编码的图像
                setCaptchaId(captchaResponse.uuid || "")     // 存储图像验证码的id
            }
        }, [queryCaptchaHandler, setCaptchaId]);
        const fetchCaptchaRef = useRef(fetchCaptcha);

        useEffect(() => {
            fetchCaptchaRef.current = fetchCaptcha;
        }, [fetchCaptcha]);

        useEffect(() =>
        {
            const timer = window.setTimeout(() => {
                void fetchCaptchaRef.current();
            }, 0);
            return () => window.clearTimeout(timer);
        }, [])

        useImperativeHandle(ref, () => ({
            refreshCaptcha: fetchCaptcha
        }), [fetchCaptcha])

        return <ImageCaptcha name={captchaItemId} codeImage={captcha} busy={loading} onRefresh={fetchCaptcha} />
    })

export default CaptchaFormItem;
